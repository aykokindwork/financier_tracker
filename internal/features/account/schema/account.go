package schema

import (
	"strings"
	"time"

	"github.com/aykokindwork/financier_tracker/internal/features/account/model"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
)

// RenameAccountRequest: валюту сменить нельзя, 500 тенге стали бы 500 долларами.
type RenameAccountRequest struct {
	Name string `json:"name" binding:"required,max=100"`
}

func (r *RenameAccountRequest) Validate() error {
	r.Name = strings.TrimSpace(r.Name)
	if r.Name == "" {
		return apperr.ErrInvalidName
	}

	return nil
}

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
	Date   string    `json:"date"   binding:"required,datetime=2006-01-02" format:"date"`
	Day    time.Time `json:"-"`
}

func (r *SetOpeningRequest) Validate() (err error) {
	r.Day, err = time.Parse(dayLayout, r.Date)
	return err
}

type OpeningResponse struct {
	Amount int64  `json:"amount"`
	Date   string `json:"date" format:"date"`
	Source string `json:"source" enums:"manual,statement"` // manual: ввёл человек, statement: взято из выписки
}

func NewOpening(a model.Account) *OpeningResponse {
	if a.OpeningDate == nil {
		return nil
	}

	return &OpeningResponse{Amount: *a.OpeningAmount, Date: a.OpeningDate.Format(dayLayout), Source: *a.OpeningSource}
}

type AccountResponse struct {
	ID        int64     `json:"id"`
	Name      string    `json:"name"`
	Currency  string    `json:"currency"`
	CreatedAt time.Time `json:"created_at"`

	Balance int64            `json:"balance"`
	Opening *OpeningResponse `json:"opening"` // null: точку отсчёта не задали, считаем с нуля
}
