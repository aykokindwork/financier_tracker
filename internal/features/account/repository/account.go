package repository

import (
	"context"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/aykokindwork/financier_tracker/internal/features/account/model"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
	"github.com/aykokindwork/financier_tracker/internal/platform/storage/storerr"
)

type AccountRepository struct{ db *gorm.DB }

func NewAccountRepository(db *gorm.DB) *AccountRepository {
	return &AccountRepository{db: db}
}

func (r *AccountRepository) Create(ctx context.Context, a *model.Account) error {
	return storerr.Create(r.db.WithContext(ctx).Create(a).Error)
}

// balances считает баланс: точка отсчёта плюс движения денег после неё, но раньше until.
// Счёт без точки отсчёта начинается с нуля и берёт все операции.
const balances = `SELECT a.*, (COALESCE(a.opening_amount, 0) + COALESCE(t.sum, 0))::bigint AS balance
FROM accounts a
LEFT JOIN LATERAL (
    SELECT SUM(amount) AS sum
    FROM account_movements
    WHERE account_id = a.id AND occurred_at < ?
      AND occurred_at >= COALESCE((a.opening_date + 1)::timestamp AT TIME ZONE 'UTC', '-infinity')
) t ON true
WHERE a.user_id = ? AND a.deleted_at IS NULL`

func (r *AccountRepository) ListBalances(
	ctx context.Context, userID int64, until time.Time,
) ([]model.AccountBalance, error) {
	var out []model.AccountBalance
	err := r.db.WithContext(ctx).Raw(balances+" ORDER BY a.id", until, userID).Scan(&out).Error
	return out, err
}

func (r *AccountRepository) GetBalance(
	ctx context.Context, userID, id int64, until time.Time,
) (model.AccountBalance, error) {
	var out model.AccountBalance
	res := r.db.WithContext(ctx).Raw(balances+" AND a.id = ?", until, userID, id).Scan(&out)
	if res.Error == nil && res.RowsAffected == 0 {
		return out, apperr.ErrNotFound
	}

	return out, res.Error
}

func (r *AccountRepository) SetOpening(ctx context.Context, userID, id, amount int64, date time.Time) error {
	res := r.db.WithContext(ctx).Model(&model.Account{}).Where("id = ? AND user_id = ?", id, userID).
		Updates(map[string]any{"opening_amount": amount, "opening_date": date, "opening_source": model.OpeningManual})
	if res.Error == nil && res.RowsAffected == 0 {
		return apperr.ErrNotFound
	}

	return res.Error
}

// OfferOpening ставит точку отсчёта из выписки, если счёт её принимает, и возвращает счёт, каким он стал.
// Строка заблокирована: иначе ввод человека между проверкой и записью был бы затёрт.
func (r *AccountRepository) OfferOpening(
	ctx context.Context, userID, id, amount int64, date time.Time,
) (a model.Account, taken bool, err error) {
	err = r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND user_id = ?", id, userID).First(&a).Error
		if err != nil {
			return storerr.Find(err)
		}

		if !a.TakesStatement(date) {
			return nil
		}

		a, taken = a.WithStatement(amount, date), true
		return tx.Select("opening_amount", "opening_date", "opening_source").Updates(&a).Error
	})
	return a, taken, err
}

// ListByUserID отдаёт счета без баланса: импорту он не нужен.
func (r *AccountRepository) ListByUserID(ctx context.Context, userID int64) ([]model.Account, error) {
	var out []model.Account
	err := r.db.WithContext(ctx).Where("user_id = ?", userID).Order("id").Find(&out).Error
	return out, err
}

// Ownership: фильтр по user_id прямо в запросе. Чужой id = ErrNotFound.
func (r *AccountRepository) GetByID(ctx context.Context, userID, id int64) (model.Account, error) {
	var a model.Account
	err := r.db.WithContext(ctx).Where("id = ? AND user_id = ?", id, userID).First(&a).Error
	return a, storerr.Find(err)
}

func (r *AccountRepository) Rename(ctx context.Context, userID, id int64, name string) error {
	res := r.db.WithContext(ctx).Model(&model.Account{}).Where("id = ? AND user_id = ?", id, userID).Update("name", name)
	if res.Error == nil && res.RowsAffected == 0 {
		return apperr.ErrNotFound
	}

	return storerr.Create(res.Error)
}

// Delete помечает счёт удалённым. Если есть операции, ничего не меняет.
// FOR UPDATE ждёт тех, кто прямо сейчас пишет операцию, и не пускает новых: см. holdRefs.
func (r *AccountRepository) Delete(ctx context.Context, userID, id int64) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var a model.Account
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND user_id = ?", id, userID).First(&a).Error
		if err != nil {
			return storerr.Find(err)
		}

		var used bool
		err = tx.Raw(`SELECT EXISTS (SELECT 1 FROM transactions
			WHERE (account_id = ? OR transfer_account_id = ?) AND deleted_at IS NULL)`, id, id).Scan(&used).Error
		if err != nil {
			return err
		}

		if used {
			return apperr.ErrAccountInUse
		}

		return tx.Delete(&a).Error
	})
}
