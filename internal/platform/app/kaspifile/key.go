package kaspifile

import "fmt"

// Keys строит ключ идемпотентности для каждой операции выписки (ops сверху вниз, новые первыми).
//
// Id и времени в выписке нет, поэтому одинаковые операции различает порядковый номер
// среди операций с той же датой, суммой и видом. Номера идут снизу вверх, от старых к новым:
// новая операция получает следующий номер и не сдвигает уже сохранённые.
//
// Описания в ключе нет: оно зависит от языка выписки.
// Формат менять нельзя: старые операции перестанут узнаваться и загрузятся второй раз.
func Keys(accountID int64, ops []Operation) []string {
	keys := make([]string, len(ops))
	seen := map[string]int{}
	for i := len(ops) - 1; i >= 0; i-- {
		op := ops[i]
		base := fmt.Sprintf("kaspi:%d:%s:%d:%s",
			accountID, op.OccurredAt.Format("2006-01-02"), op.Amount, keyType(op.Type))
		seen[base]++
		keys[i] = fmt.Sprintf("%s:%d", base, seen[base])
	}

	return keys
}

// keyType: новые виды операций тоже должны давать "other". Раньше они были неизвестны
// и сохранялись с этим словом, иначе после обновления словаря появятся дубли.
func keyType(t Type) Type {
	switch t {
	case TypeTopUp, TypeTransfer, TypeOwnAccount, TypePurchase, TypeWithdrawal:
		return t
	default:
		return TypeOther
	}
}
