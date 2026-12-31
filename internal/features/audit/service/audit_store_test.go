package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
	"github.com/aykokindwork/financier_tracker/internal/platform/brokers/kafkax"
)

func TestAuditStore_BadRecord(t *testing.T) {
	for _, body := range []string{"{", "{}", `{"status":200}`} {
		err := NewAuditStore(nil).Handle(context.Background(), kafkax.Message{Value: []byte(body)})
		require.ErrorIs(t, err, apperr.ErrEventInvalid, body)
	}
}
