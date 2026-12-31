package service

import (
	"strings"
	"unicode"

	categorymodel "github.com/aykokindwork/financier_tracker/internal/features/category/model"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/kaspifile"
)

// Категории для операций, которым не нашлось своей.
const (
	defaultExpenseCategory = "Без категории"
	defaultIncomeCategory  = "Другие доходы"
)

// kaspiDictionary это встроенный словарь. words ищем в названии целыми словами,
// вид операции должен совпасть: перевод человеку не станет покупкой из-за похожего имени.
// Часть названий Kaspi переводит на язык выписки, поэтому они записаны на трёх языках.
var kaspiDictionary = []struct {
	typ      kaspifile.Type
	words    string
	category string
}{
	{kaspifile.TypePurchase, "magnum", "Продукты"},
	{kaspifile.TypePurchase, "kfc", "Кафе и рестораны"},
	{kaspifile.TypePurchase, "avtobys", "Транспорт"},
	{kaspifile.TypePurchase, "onay", "Транспорт"},
	{kaspifile.TypePurchase, "парковка", "Транспорт"},
	{kaspifile.TypePurchase, "көлік тұрағы", "Транспорт"},
	{kaspifile.TypePurchase, "yandex go", "Транспорт"},
	{kaspifile.TypePurchase, "яндекс go", "Транспорт"},
	{kaspifile.TypePurchase, "яндекс такси", "Транспорт"},
	{kaspifile.TypePurchase, "вузы и колледжи", "Образование"},
	{kaspifile.TypePurchase, "жоо және колледждер", "Образование"},
	{kaspifile.TypeOwnAccount, "kaspi red", "Кредиты"},
	{kaspifile.TypeOwnAccount, "kaspi кредита", "Кредиты"},
	{kaspifile.TypeOwnAccount, "kaspi credit", "Кредиты"},
	{kaspifile.TypeOwnAccount, "kaspi несиені", "Кредиты"},
	{kaspifile.TypeTopUp, "зарплата", "Зарплата"},
	{kaspifile.TypeTopUp, "salary", "Зарплата"},
	{kaspifile.TypeTopUp, "жалақы", "Зарплата"},
}

// Категория по виду операции, если в словаре названия нет.
var (
	kaspiExpenseByType = map[kaspifile.Type]string{
		kaspifile.TypeTransfer:   "Переводы",
		kaspifile.TypeOwnAccount: "Переводы",
		kaspifile.TypeWithdrawal: "Наличные",
	}
	kaspiIncomeByType = map[kaspifile.Type]string{
		kaspifile.TypeTopUp:      "Пополнения",
		kaspifile.TypeTransfer:   "Пополнения",
		kaspifile.TypeOwnAccount: "Пополнения",
		kaspifile.TypePurchase:   "Возвраты",
	}
)

// kaspiClassifier выбирает категорию: правило пользователя, словарь, вид операции, категория по умолчанию.
type kaspiClassifier struct {
	rules    map[categorymodel.RuleKey]categorymodel.Category
	existing map[string]categorymodel.Category // категории пользователя по имени
}

// classify ничего не создаёт: если категории ещё нет, у неё ID 0.
// isDefault значит, что своей категории не нашлось.
func (k kaspiClassifier) classify(op kaspifile.Operation) (c categorymodel.Category, isDefault bool, err error) {
	kind, _ := kindAndAmount(op.Amount)

	if c, ok := k.rules[categorymodel.RuleKey{MerchantKey: categorymodel.MerchantKey(op.Details), Kind: kind}]; ok {
		return c, false, nil
	}

	if name := builtinCategory(op, kind); name != "" {
		c, ok := k.existing[name]
		if !ok {
			return categorymodel.Category{Name: name, Kind: kind}, false, nil
		}

		if c.Kind == kind {
			return c, false, nil
		}
		// Имя занято категорией другого вида: не мешаем импорту, берём категорию по умолчанию.
	}

	name := defaultIncomeCategory
	if kind == categorymodel.CategoryKindExpense {
		name = defaultExpenseCategory
	}

	c, ok := k.existing[name]
	if !ok {
		return categorymodel.Category{Name: name, Kind: kind}, true, nil
	}

	if c.Kind != kind {
		return categorymodel.Category{}, false, apperr.ErrDefaultCategoryKind
	}

	return c, true, nil
}

func builtinCategory(op kaspifile.Operation, kind string) string {
	if kind == categorymodel.CategoryKindIncome && op.Type != kaspifile.TypeTopUp {
		return kaspiIncomeByType[op.Type] // возврат из Magnum это возврат, а не продукты
	}

	words := asWords(op.Details)
	for _, d := range kaspiDictionary {
		// Пополнение с минусом (отмена) зарплатой не считаем.
		incomeEntry := d.typ == kaspifile.TypeTopUp
		if d.typ == op.Type && incomeEntry == (kind == categorymodel.CategoryKindIncome) &&
			strings.Contains(words, " "+d.words+" ") {
			return d.category
		}
	}

	if kind == categorymodel.CategoryKindIncome {
		return kaspiIncomeByType[op.Type]
	}

	return kaspiExpenseByType[op.Type]
}

// asWords оставляет только слова через один пробел, с пробелами по краям: «KFC-2» это « kfc 2 ».
func asWords(s string) string {
	// Kaspi печатает казахскую «ә» похожим латинским символом U+0259, в словаре обычная U+04D9.
	s = strings.ReplaceAll(strings.ToLower(s), "\u0259", "\u04d9")
	words := strings.FieldsFunc(s, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	return " " + strings.Join(words, " ") + " "
}
