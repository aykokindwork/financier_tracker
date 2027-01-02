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
	// Заполняет только импорт Kaspi.
	Pending       int              // банк ещё не подтвердил, не сохранены
	Uncategorized int              // сохранены в категорию по умолчанию
	Similar       int              // новые, похожие на записанные раньше
	Balance       *KaspiBalance    // nil: сравнить не с чем
	Errors        []ImportRowError // не больше 100 первых; Failed считает все
}
