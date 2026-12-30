package service

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/aykokindwork/financier_tracker/internal/model"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/kaspifile"
)

func TestKaspiClassify_Builtin(t *testing.T) {
	for _, tc := range []struct {
		typ     kaspifile.Type
		amount  int64
		details string
		want    string
		def     bool
	}{
		{kaspifile.TypePurchase, -1, "Magnum Cash&Carry", "Продукты", false},
		{kaspifile.TypePurchase, -1, "KFC-2", "Кафе и рестораны", false},
		{kaspifile.TypePurchase, -1, "Билет Onay. Оплата проезда", "Транспорт", false},
		{kaspifile.TypePurchase, -1, "Билет AVTOBYS. Оплата проезда", "Транспорт", false},
		{kaspifile.TypePurchase, -1, "Yandex.Go", "Транспорт", false},
		{kaspifile.TypePurchase, -1, "Вузы и колледжи", "Образование", false},
		{kaspifile.TypePurchase, -1, "ЖОО ж\u0259не колледждер", "Образование", false}, // латинская ə, как в файле
		{kaspifile.TypePurchase, -1, "ЖОО және колледждер", "Образование", false},
		{kaspifile.TypePurchase, -1, "Dostyk Plaza ОСО. Көлік тұрағы", "Транспорт", false},
		{kaspifile.TypeOwnAccount, -1, "Pay for Kaspi Red", "Кредиты", false},
		{kaspifile.TypeOwnAccount, -1, "Pay for Kaspi Credit", "Кредиты", false},
		{kaspifile.TypeOwnAccount, -1, "Kaspi Red-ке төлем жасау", "Кредиты", false},
		{kaspifile.TypeOwnAccount, -1, "Kaspi Несиені төлеу", "Кредиты", false},
		{kaspifile.TypeTopUp, 1, "Salary", "Зарплата", false},
		{kaspifile.TypeTopUp, 1, "Жалақы", "Зарплата", false},
		{kaspifile.TypePurchase, -1, "Magnumov", "Без категории", true}, // только целое слово
		{kaspifile.TypePurchase, 1, "Magnum Cash&Carry", "Возвраты", false},
		{kaspifile.TypeOwnAccount, -1, "Оплата Kaspi Red", "Кредиты", false},
		{kaspifile.TypeOwnAccount, -1, "Оплата Kaspi Кредита", "Кредиты", false},
		{kaspifile.TypeOwnAccount, -1, "На депозит", "Переводы", false},
		{kaspifile.TypeTransfer, -1, "Magnum M.", "Переводы", false}, // перевод, а не покупка
		{kaspifile.TypeWithdrawal, -1, "Банкомат", "Наличные", false},
		{kaspifile.TypeWithdrawal, 1, "Банкомат", "Другие доходы", true},
		{kaspifile.TypeTopUp, 1, "Зарплата", "Зарплата", false},
		{kaspifile.TypeTopUp, 1, "С карты другого банка", "Пополнения", false},
		{kaspifile.TypeTopUp, -1, "Зарплата", "Без категории", true},
		{kaspifile.TypeOther, 1, "Кэшбэк", "Другие доходы", true},
		{kaspifile.TypeOther, -1, "Комиссия", "Без категории", true},
	} {
		c, def, err := kaspiClassifier{}.classify(kaspifile.Operation{Type: tc.typ, Amount: tc.amount, Details: tc.details})
		require.NoError(t, err)
		require.Equal(t, tc.want, c.Name, tc.details)
		require.Equal(t, tc.def, def, tc.details)
		kind, _ := kindAndAmount(tc.amount)
		require.Equal(t, kind, c.Kind, tc.details)
	}
}

func TestKaspiClassify_UserRuleWins(t *testing.T) {
	work := model.Category{ID: 5, Name: "Обеды", Kind: model.CategoryKindExpense}
	k := kaspiClassifier{rules: map[model.RuleKey]model.Category{
		{MerchantKey: "magnum cash&carry", Kind: model.CategoryKindExpense}: work,
	}}
	op := kaspifile.Operation{Type: kaspifile.TypePurchase, Amount: -1, Details: "  MAGNUM   Cash&Carry "}

	c, def, err := k.classify(op)
	require.NoError(t, err)
	require.False(t, def)
	require.Equal(t, work, c)

	op.Amount = 1 // правило для расхода к возврату не применяется
	c, _, err = k.classify(op)
	require.NoError(t, err)
	require.Equal(t, "Возвраты", c.Name)
}

func TestKaspiClassify_NameTakenByOtherKind(t *testing.T) {
	k := kaspiClassifier{existing: map[string]model.Category{
		"Продукты": {ID: 1, Name: "Продукты", Kind: model.CategoryKindIncome},
	}}
	op := kaspifile.Operation{Type: kaspifile.TypePurchase, Amount: -1, Details: "Magnum"}
	c, def, err := k.classify(op)
	require.NoError(t, err)
	require.True(t, def)
	require.Equal(t, defaultExpenseCategory, c.Name)

	k.existing[defaultExpenseCategory] = model.Category{ID: 2, Name: defaultExpenseCategory, Kind: model.CategoryKindIncome}
	_, _, err = k.classify(op)
	require.ErrorIs(t, err, apperr.ErrDefaultCategoryKind)
}
