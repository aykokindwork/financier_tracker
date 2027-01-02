package schema

type DuplicatesQuery struct {
	Limit int `form:"limit" binding:"omitempty,min=1,max=200"`
}

// DuplicatesResponse: more значит, что после разбора этих пар найдутся ещё.
type DuplicatesResponse struct {
	Pairs []DuplicateResponse `json:"pairs"`
	More  bool                `json:"more"`
}

type DuplicateResponse struct {
	First  SourcedTransactionResponse `json:"first"`
	Second SourcedTransactionResponse `json:"second"`
}

// SourcedTransactionResponse: source это manual, kaspi или csv.
type SourcedTransactionResponse struct {
	TransactionResponse
	Source string `json:"source" enums:"manual,kaspi,csv"`
}

type IgnoreDuplicateRequest struct {
	FirstID  int64 `json:"first_id" binding:"required,gt=0"`
	SecondID int64 `json:"second_id" binding:"required,gt=0"`
}
