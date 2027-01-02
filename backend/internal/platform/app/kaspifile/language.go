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
	balance       string          // слова в строке с остатком: дата бывает и после них, и перед ними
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

var english = language{
	tableHeader:   []string{"Date", "Amount", "Transaction", "Details"},
	summaryHeader: "Transaction summary",
	balance:       "Card balance",
	types: map[string]Type{
		"Replenishment":            TypeTopUp,
		"Transfers":                TypeTransfer,
		"Transfer to your account": TypeOwnAccount,
		"Purchases":                TypePurchase,
		"Withdrawals":              TypeWithdrawal,
	},
	summary: map[string]Type{
		"Replenishment":              TypeTopUp,
		"Transfers":                  TypeTransfer,
		"Transfers to your accounts": TypeOwnAccount,
		"Purchases":                  TypePurchase,
		"Withdrawals":                TypeWithdrawal,
	},
}

var kazakh = language{
	tableHeader:   []string{"Күні", "Сомасы", "Операция", "Толығырақ"},
	summaryHeader: "Карта бойынша операциялардың қысқаша мазмұны",
	balance:       "қолжетімді",
	types: map[string]Type{
		"Толықтыру":           TypeTopUp,
		"Аударым":             TypeTransfer,
		"Өз шотыңызға аудару": TypeOwnAccount,
		"Зат сатып алу":       TypePurchase,
		"Ақша алу":            TypeWithdrawal,
	},
	summary: map[string]Type{
		"Толықтыру":              TypeTopUp,
		"Аударым":                TypeTransfer,
		"Өз шоттарыңызға аудару": TypeOwnAccount,
		"Зат сатып алу":          TypePurchase,
		"Ақша алу":               TypeWithdrawal,
	},
}

var languages = []language{russian, english, kazakh}

// findTable ищет заголовок таблицы операций. По нему же узнаём язык выписки.
func findTable(lines []line) (header int, lang language, ok bool) {
	for i, l := range lines {
		for _, lang := range languages {
			if lang.isTableHeader(l) {
				return i, lang, true
			}
		}
	}

	return 0, language{}, false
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
