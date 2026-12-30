package kaspifile

import "strings"

// Type это вид операции. Он не зависит от языка выписки.
type Type string

const (
	TypeTopUp      Type = "top_up"
	TypeTransfer   Type = "transfer"
	TypeOwnAccount Type = "own_account_transfer"
	TypePurchase   Type = "purchase"
	TypeWithdrawal Type = "withdrawal"
	TypeOther      Type = "other" // вид, которого мы ещё не встречали
)

// language хранит подписи выписки на одном языке. Новый язык это ещё одно такое значение.
type language struct {
	tableHeader   []string
	summaryHeader string
	balance       string          // начало строки с остатком
	types         map[string]Type // колонка «Операция»
	summary       map[string]Type // строки итогов
}

var russian = language{
	tableHeader:   []string{"Дата", "Сумма", "Операция", "Детали"},
	summaryHeader: "Краткое содержание операций",
	balance:       "Доступно на",
	types: map[string]Type{
		"Пополнение":           TypeTopUp,
		"Перевод":              TypeTransfer,
		"Перевод на свой счет": TypeOwnAccount,
		"Покупка":              TypePurchase,
		"Снятие":               TypeWithdrawal,
	},
	summary: map[string]Type{
		"Пополнения":             TypeTopUp,
		"Переводы":               TypeTransfer,
		"Переводы на свои счета": TypeOwnAccount,
		"Покупки":                TypePurchase,
		"Снятия":                 TypeWithdrawal,
	},
}

func (g language) isTableHeader(l line) bool {
	if len(l.cells) != len(g.tableHeader) {
		return false
	}

	for i, want := range g.tableHeader {
		if l.cells[i].text != want {
			return false
		}
	}

	return true
}

func (g language) typeOf(s string) Type {
	if t, ok := g.types[strings.ReplaceAll(s, "ё", "е")]; ok {
		return t
	}

	return TypeOther
}
