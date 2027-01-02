package kaspifile

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestKeys(t *testing.T) {
	ride := Operation{OccurredAt: day(21), Amount: -12000, Type: TypePurchase, Details: "Автобус"}
	other := ride
	other.Details = "Bus" // другой язык, та же операция
	income := ride
	income.Amount = 12000

	keys := Keys(7, []Operation{ride, income, ride})
	require.Equal(t, []string{
		"kaspi:7:2026-12-21:-12000:purchase:2",
		"kaspi:7:2026-12-21:12000:purchase:1",
		"kaspi:7:2026-12-21:-12000:purchase:1",
	}, keys)

	// Вечером сверху появилась ещё одна поездка: старые ключи не изменились.
	require.Equal(t, keys, Keys(7, []Operation{ride, ride, income, ride})[1:])
	require.Equal(t, keys, Keys(7, []Operation{other, income, other}))
	require.NotEqual(t, keys, Keys(8, []Operation{ride, income, ride}))
}

func TestKeys_NewTypeKeepsOldKey(t *testing.T) {
	op := Operation{OccurredAt: day(1), Amount: 100, Type: TypeOther}
	learned := op
	learned.Type = "cashback" // вид добавили в словарь позже
	require.Equal(t, Keys(1, []Operation{op}), Keys(1, []Operation{learned}))
}
