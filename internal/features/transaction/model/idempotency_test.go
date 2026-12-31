package model

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// Отпечатки уже лежат в базе. Изменится формула, и повтор старого запроса получит 409 вместо ответа.
func TestRequestHash_Stable(t *testing.T) {
	tx := Transaction{AccountID: 1, CategoryID: 2, Amount: 300, Description: "milk"}
	require.Equal(t, "8ea1c48d2b1a5a33b01d3d4fcaa539514f35d63892ecc3142892e4f1c0e98bae", RequestHash(tx))
	tx.TransferAccountID = new(int64)
	require.NotEqual(t, "8ea1c48d2b1a5a33b01d3d4fcaa539514f35d63892ecc3142892e4f1c0e98bae", RequestHash(tx))
}
