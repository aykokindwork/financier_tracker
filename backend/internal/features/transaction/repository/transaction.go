package repository

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"time"

	categorymodel "github.com/aykokindwork/financier_tracker/internal/features/category/model"
	"github.com/aykokindwork/financier_tracker/internal/features/transaction/model"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
	"github.com/aykokindwork/financier_tracker/internal/platform/observability/tracing"
	"github.com/aykokindwork/financier_tracker/internal/platform/storage/storerr"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const insertEvents = `INSERT INTO outbox_events (event_type, user_id, trace_parent, payload)
SELECT 'transaction.created', user_id, ?, jsonb_build_object(
    'transaction_id', id, 'user_id', user_id, 'account_id', account_id,
    'category_id', category_id, 'kind', kind, 'amount', amount, 'occurred_at', occurred_at)
FROM `

type TransactionRepository struct {
	db *gorm.DB
}

func NewTransactionRepository(db *gorm.DB) *TransactionRepository {
	return &TransactionRepository{db: db}
}

func (r *TransactionRepository) CreateIdempotent(
	ctx context.Context,
	t *model.Transaction,
) (model.Transaction, bool, error) {
	var created bool
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := holdUser(tx, t.UserID); err != nil {
			return err
		}

		if err := holdRefs(tx, *t); err != nil {
			return err
		}

		res := tx.Clauses(clause.OnConflict{
			Columns: []clause.Column{
				{Name: "user_id"},
				{Name: "idempotency_key"}},
			DoNothing: true,
		}).Create(t)
		if res.Error != nil || res.RowsAffected == 0 {
			return res.Error
		}

		created = true
		if t.TransferAccountID != nil { // в отчёты перевод не входит
			return nil
		}

		return tx.Exec(insertEvents+"transactions WHERE id = ?", tracing.Inject(ctx), t.ID).Error
	})
	if err != nil {
		return model.Transaction{}, false, err
	}

	if created {
		return *t, true, nil
	}

	var existing model.Transaction
	err = r.db.WithContext(ctx).Unscoped(). // ключ удалённой операции тоже занят
						Where("user_id = ? AND idempotency_key = ?", t.UserID, *t.IdempotencyKey).
						First(&existing).Error
	return existing, false, storerr.Find(err)
}

func (r *TransactionRepository) GetByID(ctx context.Context, userID, id int64) (model.Transaction, error) {
	var t model.Transaction
	err := r.db.WithContext(ctx).Where("id = ? AND user_id = ?", id, userID).First(&t).Error
	return t, storerr.Find(err)
}

func (r *TransactionRepository) List(
	ctx context.Context,
	userID int64,
	f model.TransactionFilter,
) ([]model.Transaction, error) {
	q := r.db.WithContext(ctx).Where("user_id = ?", userID)
	if f.AccountID != nil {
		q = q.Where("(account_id = ? OR transfer_account_id = ?)", *f.AccountID, *f.AccountID)
	}

	if f.CategoryID != nil {
		q = q.Where("category_id = ?", *f.CategoryID)
	}

	if f.From != nil {
		q = q.Where("occurred_at >= ?", *f.From)
	}

	if f.To != nil {
		q = q.Where("occurred_at <= ?", *f.To)
	}

	if f.After != nil {
		q = q.Where("(occurred_at, id) < (?, ?)", f.After.OccurredAt, f.After.ID)
	}

	var out []model.Transaction
	err := q.Order("occurred_at DESC, id DESC").Limit(f.Limit).Offset(f.Offset).Find(&out).Error
	return out, err
}

// CreateBatch вставляет пачку одним запросом. Строки, чей (user_id, idempotency_key) уже есть,
// пропускаются. Возвращает число вставленных и индексы (во входном срезе) пропущенных.
func (r *TransactionRepository) CreateBatch(
	ctx context.Context,
	txs []model.Transaction,
) (int, []int, error) {
	if len(txs) == 0 {
		return 0, nil, nil
	}

	var sb strings.Builder
	sb.WriteString("WITH ins AS (")
	sb.WriteString("INSERT INTO transactions " +
		"(user_id, account_id, category_id, kind, amount, occurred_at, description, idempotency_key, request_hash) VALUES ")
	args := make([]any, 0, len(txs)*9)
	for i, t := range txs {
		if i > 0 {
			sb.WriteString(",")
		}

		sb.WriteString("(?,?,?,?,?,?,?,?,?)")
		args = append(args, t.UserID, t.AccountID, t.CategoryID, t.Kind, t.Amount,
			t.OccurredAt, t.Description, *t.IdempotencyKey, *t.RequestHash)
	}

	sb.WriteString(" ON CONFLICT (user_id, idempotency_key) DO NOTHING" +
		" RETURNING id, user_id, account_id, category_id, kind, amount, occurred_at, idempotency_key)," +
		" ev AS (" + insertEvents + "ins)" +
		" SELECT idempotency_key FROM ins")
	args = append(args, tracing.Inject(ctx))
	var keys []string
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := holdUser(tx, txs[0].UserID); err != nil { // пачка всегда одного пользователя
			return err
		}

		if err := holdRefs(tx, txs...); err != nil {
			return err
		}

		return tx.Raw(sb.String(), args...).Scan(&keys).Error
	})
	if err != nil {
		return 0, nil, err
	}

	inserted := make(map[string]struct{}, len(keys))
	for _, key := range keys {
		inserted[key] = struct{}{}
	}

	var skipped []int
	for i, t := range txs {
		if _, ok := inserted[*t.IdempotencyKey]; !ok {
			skipped = append(skipped, i)
		}
	}

	return len(inserted), skipped, nil
}

// HashesByKeys возвращает request_hash уже сохранённых строк по их ключам.
func (r *TransactionRepository) HashesByKeys(
	ctx context.Context,
	userID int64,
	keys []string,
) (map[string]string, error) {
	var found []struct {
		IdempotencyKey string
		RequestHash    string
	}
	err := r.db.WithContext(ctx).Unscoped().Model(&model.Transaction{}). // удалённые для импорта это тоже повтор
										Select("idempotency_key, request_hash").
										Where("user_id = ? AND idempotency_key IN ?", userID, keys).
										Scan(&found).Error
	if err != nil {
		return nil, err
	}

	out := make(map[string]string, len(found))
	for _, f := range found {
		out[f.IdempotencyKey] = f.RequestHash
	}

	return out, nil
}

// Update меняет присланные поля, а если remember не пустой, запоминает правило для категории.
// Операция, событие и правило пишутся в одной транзакции. request_hash остаётся прежним:
// по нему повторный импорт узнаёт исправленную операцию.
func (r *TransactionRepository) Update(
	ctx context.Context,
	userID, id int64,
	p model.TransactionPatch,
	remember *categorymodel.RuleKey,
) (model.Transaction, error) {
	var t model.Transaction
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := holdUser(tx, userID); err != nil {
			return err
		}

		if err := lock(tx, userID, id, &t); err != nil {
			return err
		}

		old := t
		apply(&t, p)
		if p.CategoryID != nil || t.TransferAccountID != nil {
			if err := holdRefs(tx, t); err != nil {
				return err
			}
		}

		if err := tx.Select("category_id", "amount", "occurred_at", "description", "transfer_account_id").Updates(&t).Error; err != nil {
			return err
		}

		if eventType, event := model.ChangeEvent(old, t); eventType != "" {
			if err := insertEvent(ctx, tx, eventType, userID, event); err != nil {
				return err
			}
		}

		if remember == nil {
			return nil
		}

		return tx.Exec(`INSERT INTO category_rules (user_id, merchant_key, kind, category_id) VALUES (?, ?, ?, ?)
			ON CONFLICT (user_id, merchant_key, kind) DO UPDATE SET category_id = EXCLUDED.category_id`,
			userID, remember.MerchantKey, remember.Kind, t.CategoryID).Error
	})
	if err != nil {
		return model.Transaction{}, err
	}

	return t, nil
}

// Delete помечает операцию удалённой и в той же транзакции пишет событие.
func (r *TransactionRepository) Delete(ctx context.Context, userID, id int64) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var t model.Transaction
		if err := lock(tx, userID, id, &t); err != nil {
			return err
		}

		if err := tx.Delete(&t).Error; err != nil {
			return err
		}

		if t.TransferAccountID != nil {
			return nil
		}

		return insertEvent(ctx, tx, model.EventTransactionDeleted, userID, t.EventData())
	})
}

// lock читает операцию и держит её до конца транзакции. Иначе два одновременных запроса
// увидели бы одни и те же старые значения, и сумма вычлась бы дважды.
func lock(tx *gorm.DB, userID, id int64, t *model.Transaction) error {
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("id = ? AND user_id = ?", id, userID).First(t).Error
	return storerr.Find(err)
}

// holdUser до конца транзакции не даёт удалить аккаунт. Вызывать первым: в том же порядке блокирует удаление.
// Ключ на users взял бы ту же блокировку сам, но позже, когда счета уже заняты.
func holdUser(tx *gorm.DB, userID int64) error {
	res := tx.Exec("SELECT 1 FROM users WHERE id = ? FOR KEY SHARE", userID)
	if res.Error == nil && res.RowsAffected == 0 {
		return apperr.ErrUnauthorized // аккаунт удалили, пока шёл запрос
	}

	return res.Error
}

// holdRefs проверяет, что счета и категории операций не удалены, и до конца транзакции не даёт их удалить.
// Проверки в сервисе мало: между ней и записью счёт могли удалить. FOR KEY SHARE не мешает
// другим операциям, ждёт только удаление счёта (FOR UPDATE).
func holdRefs(tx *gorm.DB, txs ...model.Transaction) error {
	accounts, categories := map[int64]struct{}{}, map[int64]struct{}{}
	for _, t := range txs {
		accounts[t.AccountID] = struct{}{}
		categories[t.CategoryID] = struct{}{}
		if t.TransferAccountID != nil {
			accounts[*t.TransferAccountID] = struct{}{}
		}
	}

	if err := hold(tx, "accounts", accounts, apperr.ErrAccountNotFound); err != nil {
		return err
	}

	return hold(tx, "categories", categories, apperr.ErrCategoryNotFound)
}

func hold(tx *gorm.DB, table string, ids map[int64]struct{}, notFound error) error {
	var found []int64
	err := tx.Table(table).Clauses(clause.Locking{Strength: "KEY SHARE"}).
		Where("id IN ? AND deleted_at IS NULL", slices.Collect(maps.Keys(ids))).Pluck("id", &found).Error
	if err != nil {
		return err
	}

	if len(found) != len(ids) {
		return notFound
	}

	return nil
}

func apply(t *model.Transaction, p model.TransactionPatch) {
	if p.CategoryID != nil {
		t.CategoryID = *p.CategoryID
	}

	if p.Amount != nil {
		t.Amount = *p.Amount
	}

	if p.OccurredAt != nil {
		t.OccurredAt = *p.OccurredAt
	}

	if p.Description != nil {
		t.Description = *p.Description
	}

	if p.TransferAccountID != nil {
		t.TransferAccountID = p.TransferAccountID
		if *p.TransferAccountID == 0 {
			t.TransferAccountID = nil
		}
	}
}

func insertEvent(ctx context.Context, tx *gorm.DB, eventType string, userID int64, event any) error {
	payload, err := json.Marshal(event)
	if err != nil {
		return err
	}

	return tx.Exec("INSERT INTO outbox_events (event_type, user_id, trace_parent, payload) VALUES (?, ?, ?, ?::jsonb)",
		eventType, userID, tracing.Inject(ctx), string(payload)).Error
}

// SumByAccount это приход минус расход по счёту вместе с переводами. from включительно, to нет.
func (r *TransactionRepository) SumByAccount(ctx context.Context, userID, accountID int64, from, to time.Time) (int64, error) {
	var sum int64
	err := r.db.WithContext(ctx).Table("account_movements").
		Select("COALESCE(SUM(amount), 0)::bigint").
		Where("user_id = ? AND account_id = ? AND occurred_at >= ? AND occurred_at < ?", userID, accountID, from, to).
		Scan(&sum).Error
	return sum, err
}
