package schema

import (
	"strings"
	"time"

	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
)

type CreateAccountRequest struct {
	Name     string `json:"name"     binding:"required,max=100"`
	Currency string `json:"currency" binding:"required,len=3,alpha"`
}

func (r *CreateAccountRequest) Validate() error {
	r.Name = strings.TrimSpace(r.Name)
	r.Currency = strings.ToUpper(r.Currency)
	if r.Name == "" {
		return apperr.ErrInvalidName
	}

	return nil
}

const dayLayout = "2006-01-02"

// SetOpeningRequest: Amount указатель, потому что 0 это допустимая сумма. Минус тоже: бывает овердрафт.
type SetOpeningRequest struct {
	Amount *int64    `json:"amount" binding:"required"`
	Date   string    `json:"date"   binding:"required,datetime=2006-01-02"`
	Day    time.Time `json:"-"`
}

func (r *SetOpeningRequest) Validate() (err error) {
	r.Day, err = time.Parse(dayLayout, r.Date)
	return err
}

type OpeningResponse struct {
	Amount int64  `json:"amount"`
	Date   string `json:"date"`
}

func NewOpening(amount *int64, date *time.Time) *OpeningResponse {
	if amount == nil || date == nil {
		return nil
	}

	return &OpeningResponse{Amount: *amount, Date: date.Format(dayLayout)}
}

type AccountResponse struct {
	ID        int64     `json:"id"`
	Name      string    `json:"name"`
	Currency  string    `json:"currency"`
	CreatedAt time.Time `json:"created_at"`

	Balance int64            `json:"balance"`
	Opening *OpeningResponse `json:"opening"` // null: точку отсчёта не задали, считаем с нуля
}
