//go:build integration

package integration_test

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	budgetmodel "github.com/aykokindwork/financier_tracker/internal/features/budget/model"
	budgetrepository "github.com/aykokindwork/financier_tracker/internal/features/budget/repository"
	budgetschema "github.com/aykokindwork/financier_tracker/internal/features/budget/schema"
	budgetservice "github.com/aykokindwork/financier_tracker/internal/features/budget/service"
	outboxmodel "github.com/aykokindwork/financier_tracker/internal/features/outbox/model"
	outboxrepository "github.com/aykokindwork/financier_tracker/internal/features/outbox/repository"
	outboxservice "github.com/aykokindwork/financier_tracker/internal/features/outbox/service"
	reportrepository "github.com/aykokindwork/financier_tracker/internal/features/report/repository"
	reportservice "github.com/aykokindwork/financier_tracker/internal/features/report/service"
	"github.com/aykokindwork/financier_tracker/internal/platform/brokers/kafkax"
)

func thisMonth() time.Time { return budgetmodel.MonthOf(time.Now()) }

// spendNow записывает покупку в текущем месяце.
func (e *env) spendNow(t *testing.T, u user, category, amount int64) int64 {
	t.Helper()
	return e.addAt(t, u, category, amount, thisMonth().Format(time.RFC3339))
}

func (e *env) alerts(t *testing.T, token string) []budgetschema.AlertResponse {
	t.Helper()
	r := e.call(t, "GET", "/budget-alerts", token, nil, nil)
	require.Equal(t, http.StatusOK, r.status, string(r.body))
	return decode[[]budgetschema.AlertResponse](t, r.body)
}

// handleAlerts отдаёт обработчику все события, каждое дважды, как при повторной доставке.
func (e *env) handleAlerts(t *testing.T, newestFirst bool) {
	t.Helper()
	var events []outboxmodel.OutboxEvent
	require.NoError(t, e.db.Raw("SELECT id, event_type, payload FROM outbox_events ORDER BY id").Scan(&events).Error)
	if newestFirst {
		slices.Reverse(events)
	}

	svc := budgetservice.NewAlertService(budgetrepository.NewAlertRepository(e.db))
	for _, ev := range events {
		for range 2 {
			m := kafkax.Message{Value: ev.Payload, Headers: map[string]string{"event_type": ev.EventType}}
			require.NoError(t, svc.Handle(context.Background(), m))
		}
	}
}

func TestBudgetAlertDB_OncePerMonth(t *testing.T) {
	for _, newestFirst := range []bool{false, true} {
		t.Run(fmt.Sprint("newestFirst=", newestFirst), func(t *testing.T) {
			e := newEnv(t)
			u, stranger := e.newUser(t, "anya@test.io"), e.newUser(t, "stranger@test.io")
			cafe := e.newCategory(t, u.token, "Кафе", "expense") // без лимита
			require.Equal(t, http.StatusNoContent, e.setBudget(t, u.token, u.categoryID, 1000, "USD").status)

			e.spendNow(t, u, u.categoryID, 1000) // ровно лимит
			e.spendNow(t, u, cafe, 5000)
			e.addAt(t, u, u.categoryID, 9999, thisMonth().Add(-time.Second).Format(time.RFC3339)) // прошлый месяц
			tenge := u
			tenge.accountID = e.secondAccount(t, u, "KZT")
			e.spendNow(t, tenge, u.categoryID, 7000)
			e.transfer(t, u, "t", u.accountID, e.secondAccount(t, u, "USD"), 8000)
			e.handleAlerts(t, newestFirst)
			require.Empty(t, e.alerts(t, u.token))

			last := e.spendNow(t, u, u.categoryID, 1)
			e.handleAlerts(t, newestFirst)
			got := e.alerts(t, u.token)
			require.Len(t, got, 1)
			require.NotZero(t, got[0].CreatedAt)
			first := got[0]
			got[0].CreatedAt = time.Time{}
			require.Equal(t, budgetschema.AlertResponse{
				CategoryID: u.categoryID, Category: "Food", Month: thisMonth().Format("2006-01"),
				Currency: "USD", Limit: 1000, Spent: 1001,
			}, got[0])

			e.spendNow(t, u, u.categoryID, 500) // второго предупреждения нет
			e.removeOK(t, u.token, last)
			e.handleAlerts(t, newestFirst)
			require.Equal(t, []budgetschema.AlertResponse{first}, e.alerts(t, u.token))
			require.Empty(t, e.alerts(t, stranger.token))
		})
	}
}

func TestBudgetAlertDB_LimitChanged(t *testing.T) {
	e := newEnv(t)
	u := e.newUser(t, "anya@test.io")
	set := func(amount int64, currency string) {
		t.Helper()
		require.Equal(t, http.StatusNoContent, e.setBudget(t, u.token, u.categoryID, amount, currency).status)
	}
	set(100, "USD")
	e.spendNow(t, u, u.categoryID, 150)
	e.handleAlerts(t, false)
	require.Len(t, e.alerts(t, u.token), 1)

	set(100, "USD") // тот же лимит: предупреждение на месте
	require.Len(t, e.alerts(t, u.token), 1)
	set(200, "USD")
	require.Empty(t, e.alerts(t, u.token))
	e.handleAlerts(t, false)
	require.Empty(t, e.alerts(t, u.token))

	e.spendNow(t, u, u.categoryID, 60)
	e.handleAlerts(t, false)
	got := e.alerts(t, u.token)
	require.Len(t, got, 1)
	require.Equal(t, int64(200), got[0].Limit)
	require.Equal(t, int64(210), got[0].Spent)

	require.NoError(t, e.db.Exec(`INSERT INTO budget_alerts (category_id, month, currency, limit_amount, spent)
		VALUES (?, '2020-01-01', 'USD', 1, 2)`, u.categoryID).Error)
	set(200, "KZT")
	got = e.alerts(t, u.token)
	require.Len(t, got, 1) // история прошлых месяцев не стирается
	require.Equal(t, "2020-01", got[0].Month)

	require.Equal(t, http.StatusNoContent, e.call(t, "DELETE", categoryPath(u.categoryID)+"/budget", u.token, nil, nil).status)
	require.Empty(t, e.alerts(t, u.token))
}

// Лимит меняют, пока обработчик пишет предупреждение: предупреждения о старом лимите остаться не должно.
func TestBudgetAlertDB_ConcurrentWithLimitChange(t *testing.T) {
	e := newEnv(t)
	u := e.newUser(t, "anya@test.io")
	e.spendNow(t, u, u.categoryID, 500)
	repo := budgetrepository.NewAlertRepository(e.db)
	var userID int64
	require.NoError(t, e.db.Raw("SELECT user_id FROM categories WHERE id = ?", u.categoryID).Scan(&userID).Error)
	for range 40 {
		require.Equal(t, http.StatusNoContent, e.setBudget(t, u.token, u.categoryID, 100, "USD").status)
		_, errs := runConcurrently(8, func(i int) (resp, error) {
			if i == 0 {
				return e.doRequest("PUT", categoryPath(u.categoryID)+"/budget", u.token, nil, map[string]any{"amount": 1000, "currency": "USD"})
			}

			_, err := repo.AlertIfExceeded(context.Background(), userID, u.categoryID, thisMonth())
			return resp{}, err
		})
		for _, err := range errs {
			require.NoError(t, err)
		}

		require.Empty(t, e.alerts(t, u.token)) // лимит 1000, потрачено 500
	}
}

// Весь путь: HTTP, outbox, Kafka и два независимых обработчика одного топика.
func TestPipelineDB_TwoConsumers(t *testing.T) {
	e := newEnv(t)
	u := e.newUser(t, "anya@test.io")
	require.Equal(t, http.StatusNoContent, e.setBudget(t, u.token, u.categoryID, 300, "USD").status)
	topic := newTopic(t)
	producer := kafkax.NewProducer([]string{kafkaAddr}, topic)
	totals := kafkax.NewConsumer([]string{kafkaAddr}, topic, topic+"-totals")
	alerts := kafkax.NewConsumer([]string{kafkaAddr}, topic, topic+"-alerts")
	relay := outboxservice.NewRelay(outboxrepository.NewOutboxRepository(e.db), producer)
	agg := reportservice.NewAggregator(reportrepository.NewAggregateRepository(e.db))
	alertSvc := budgetservice.NewAlertService(budgetrepository.NewAlertRepository(e.db))

	ctx, cancel := context.WithCancel(context.Background())
	release := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() { relay.Run(ctx) })
	wg.Go(func() { alerts.Run(ctx, alertSvc.Handle) })
	wg.Go(func() {
		totals.Run(ctx, func(ctx context.Context, m kafkax.Message) error {
			select { // месячные суммы стоят, предупреждения от них не зависят
			case <-release:
				return agg.Handle(ctx, m)
			case <-ctx.Done():
				return ctx.Err()
			}
		})
	})
	defer func() {
		cancel()
		wg.Wait()
		_ = totals.Close()
		_ = alerts.Close()
		_ = producer.Close()
	}()

	e.spendNow(t, u, u.categoryID, 200)
	e.spendNow(t, u, u.categoryID, 150)
	require.Eventually(t, func() bool { return len(e.alerts(t, u.token)) == 1 }, 30*time.Second, 200*time.Millisecond)
	require.Zero(t, e.countProcessed(t))

	close(release)
	require.Eventually(t, func() bool { return e.countProcessed(t) == 2 }, 30*time.Second, 200*time.Millisecond)
	require.Empty(t, listDLQ(t, topic))
}
