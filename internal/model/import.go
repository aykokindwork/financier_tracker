package model

type ImportRowError struct {
	Line    int
	Code    string
	Message string
}

type ImportResult struct {
	TotalRows  int
	Imported   int
	Duplicates int
	Failed     int
	Errors     []ImportRowError // не больше 100 первых; Failed считает все
}
