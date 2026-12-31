package repository

import (
	"context"
	"strings"

	categorymodel "github.com/aykokindwork/financier_tracker/internal/features/category/model"
	"github.com/aykokindwork/financier_tracker/internal/features/transaction/model"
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
		return tx.Exec(insertEvents+"transactions WHERE id = ?", tracing.Inject(ctx), t.ID).Error
	})
	if err != nil {
		return model.Transaction{}, false, err
	}

	if created {
		return *t, true, nil
	}

	var existing model.Transaction
	err = r.db.WithContext(ctx).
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
		q = q.Where("account_id = ?", *f.AccountID)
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
	rows, err := r.db.WithContext(ctx).Raw(sb.String(), args...).Rows()
	if err != nil {
		return 0, nil, err
	}
	defer rows.Close()

	inserted := make(map[string]struct{}, len(txs))
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			return 0, nil, err
		}

		inserted[key] = struct{}{}
	}

	if err := rows.Err(); err != nil {
		return 0, nil, err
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
	err := r.db.WithContext(ctx).Model(&model.Transaction{}).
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

const insertCategoryEvent = `INSERT INTO outbox_events (event_type, user_id, trace_parent, payload)
SELECT 'transaction.category_changed', user_id, ?, jsonb_build_object(
    'transaction_id', id, 'user_id', user_id, 'account_id', account_id, 'old_category_id', ?::bigint,
    'category_id', category_id, 'kind', kind, 'amount', amount, 'occurred_at', occurred_at)
FROM transactions WHERE id = ?`

// ChangeCategory меняет категорию операции, а если remember не пустой, запоминает правило.
// Операция, событие и правило пишутся в одной транзакции.
func (r *TransactionRepository) ChangeCategory(
	ctx context.Context,
	userID, id, categoryID int64,
	remember *categorymodel.RuleKey,
) (model.Transaction, error) {
	var t model.Transaction
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Блокируем строку: иначе два одновременных запроса прочитают одну старую категорию
		// и сумма вычтется из неё дважды.
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND user_id = ?", id, userID).First(&t).Error
		if err != nil {
			return storerr.Find(err)
		}

		if old := t.CategoryID; old != categoryID {
			if err := tx.Model(&t).Update("category_id", categoryID).Error; err != nil {
				return err
			}

			if err := tx.Exec(insertCategoryEvent, tracing.Inject(ctx), old, id).Error; err != nil {
				return err
			}
		}

		if remember == nil {
			return nil
		}

		return tx.Exec(`INSERT INTO category_rules (user_id, merchant_key, kind, category_id) VALUES (?, ?, ?, ?)
			ON CONFLICT (user_id, merchant_key, kind) DO UPDATE SET category_id = EXCLUDED.category_id`,
			userID, remember.MerchantKey, remember.Kind, categoryID).Error
	})
	if err != nil {
		return model.Transaction{}, err
	}

	return t, nil
}
