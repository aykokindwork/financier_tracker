package schema

import "time"

type KaspiOperation struct {
	Line        int       `json:"line"`
	OccurredAt  time.Time `json:"occurred_at"`
	Kind        string    `json:"kind" enums:"income,expense"`
	Amount      int64     `json:"amount"`
	Type        string    `json:"type"`
	Description string    `json:"description"`
	Category    string    `json:"category"`
	Duplicate   bool      `json:"duplicate"`
	SimilarTo   *int64    `json:"similar_to"` // похожая операция, записанная раньше
}

type KaspiImportResponse struct {
	ImportResponse
	Pending       int           `json:"pending"`
	Uncategorized int           `json:"uncategorized"`
	Similar       int           `json:"similar"`
	Balance       *KaspiBalance `json:"balance"`
}

// KaspiBalance это остаток на конец последнего дня выписки. Difference больше нуля: у нас денег больше, чем в банке.
type KaspiBalance struct {
	Date           string `json:"date" format:"date"`
	Statement      int64  `json:"statement"`
	Account        int64  `json:"account"`
	Difference     int64  `json:"difference"`
	OpeningUpdated bool   `json:"opening_updated"`
}

type KaspiTotals struct {
	Expected int64 `json:"expected"`
	Actual   int64 `json:"actual"`
	Match    bool  `json:"match"`
}

type KaspiPreviewResponse struct {
	TotalRows  int              `json:"total_rows"`
	Pending    int              `json:"pending"`
	Failed     int              `json:"failed"`
	Similar    int              `json:"similar"`
	Errors     []ImportRowError `json:"errors"`
	Totals     *KaspiTotals     `json:"totals"`
	Operations []KaspiOperation `json:"operations"`
	Balance    *KaspiBalance    `json:"balance"`
}
