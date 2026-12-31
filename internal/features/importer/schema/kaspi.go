package schema

import "time"

type KaspiOperation struct {
	Line        int       `json:"line"`
	OccurredAt  time.Time `json:"occurred_at"`
	Kind        string    `json:"kind"`
	Amount      int64     `json:"amount"`
	Type        string    `json:"type"`
	Description string    `json:"description"`
	Category    string    `json:"category"`
	Duplicate   bool      `json:"duplicate"`
}

type KaspiImportResponse struct {
	ImportResponse
	Pending       int `json:"pending"`
	Uncategorized int `json:"uncategorized"`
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
	Errors     []ImportRowError `json:"errors"`
	Totals     *KaspiTotals     `json:"totals"`
	Operations []KaspiOperation `json:"operations"`
}
