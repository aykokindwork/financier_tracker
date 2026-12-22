package schema

type ImportRowError struct {
	Line    int    `json:"line"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

type ImportResponse struct {
	TotalRows  int              `json:"total_rows"`
	Imported   int              `json:"imported"`
	Duplicates int              `json:"duplicates"`
	Failed     int              `json:"failed"`
	Errors     []ImportRowError `json:"errors"`
}
