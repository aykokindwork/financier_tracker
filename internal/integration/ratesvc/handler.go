package ratesvc

import (
	"context"
	"fmt"
	"math/big"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
)

const maxLatestAge = 7 * 24 * time.Hour // курс старше недели текущим не считаем

type rateReader interface {
	Days(ctx context.Context, from, to time.Time) (map[string]DayRates, error)
	Latest(ctx context.Context) (time.Time, bool, error)
}

type Handler struct {
	store  rateReader
	loader interface{ Request(days []time.Time) }
}

func NewHandler(store rateReader, loader *Loader) *Handler {
	return &Handler{store: store, loader: loader}
}

func (h *Handler) Register(r *gin.Engine) {
	r.GET("/health", h.health)
	r.GET("/rates", h.period)
	r.GET("/rate", h.pair)
}

func (h *Handler) health(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
	defer cancel()
	day, ok, err := h.store.Latest(ctx)
	if err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"status": "unavailable"})
		return
	}

	latest := ""
	if ok {
		latest = day.Format(dayLayout)
	}

	c.JSON(http.StatusOK, gin.H{"status": "ok", "latest": latest})
}

type periodResponse struct {
	Base    string              `json:"base"`
	Days    map[string]DayRates `json:"days"`
	Missing []string            `json:"missing"`
}

// period отдаёт всё, что уже есть, и сразу просит загрузить остальное.
// Загрузку не ждём: месяц грузится дольше, чем готов ждать вызывающий.
func (h *Handler) period(c *gin.Context) {
	from, to, err := parsePeriod(c.Query("from"), c.Query("to"))
	if err != nil {
		_ = c.Error(err)
		return
	}

	days, err := h.store.Days(c.Request.Context(), from, to)
	if err != nil {
		_ = c.Error(err)
		return
	}

	resp := periodResponse{Base: baseCurrency, Days: days, Missing: []string{}}
	var missing []time.Time
	if now := today(); to.After(now) {
		to = now // будущих курсов ещё не существует
	}

	eachDay(from, to, func(d time.Time) {
		if days[d.Format(dayLayout)] == nil {
			missing = append(missing, d)
			resp.Missing = append(resp.Missing, d.Format(dayLayout))
		}
	})
	h.loader.Request(missing)
	c.JSON(http.StatusOK, resp)
}

func parsePeriod(from, to string) (time.Time, time.Time, error) {
	f, err1 := time.Parse(dayLayout, from)
	t, err2 := time.Parse(dayLayout, to)
	if err1 != nil || err2 != nil || f.Before(firstDay) || t.Before(f) || t.After(f.AddDate(0, 0, maxPeriod-1)) {
		return time.Time{}, time.Time{}, apperr.ErrRatesPeriod
	}

	return f, t, nil
}

// pair отдаёт последний известный курс пары.
func (h *Handler) pair(c *gin.Context) {
	from, to := c.Query("from"), c.Query("to")
	if !codeRe.MatchString(from) || !codeRe.MatchString(to) {
		_ = c.Error(apperr.ErrInvalidRateQuery)
		return
	}

	day, ok, err := h.store.Latest(c.Request.Context())
	if err != nil {
		_ = c.Error(err)
		return
	}

	if !ok || today().Sub(day) > maxLatestAge {
		_ = c.Error(fmt.Errorf("%w: no recent rates", apperr.ErrRateUnavailable))
		return
	}

	days, err := h.store.Days(c.Request.Context(), day, day)
	if err != nil {
		_ = c.Error(err)
		return
	}

	rate, err := cross(days[day.Format(dayLayout)], from, to)
	if err != nil {
		_ = c.Error(err)
		return
	}

	c.JSON(http.StatusOK, gin.H{"rate": rate, "date": day.Format(dayLayout)})
}

// cross считает курс пары через тенге.
func cross(rates DayRates, from, to string) (string, error) {
	f, okFrom := unit(rates, from)
	t, okTo := unit(rates, to)
	if !okFrom || !okTo {
		return "", apperr.ErrRateUnknown
	}

	return decimal(new(big.Rat).Quo(f, t)), nil
}

func unit(rates DayRates, code string) (*big.Rat, bool) {
	if code == baseCurrency {
		return big.NewRat(1, 1), true
	}

	return new(big.Rat).SetString(rates[code]) // нет валюты: пустая строка, ok=false
}
