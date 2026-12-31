package service

import (
	"bytes"
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	categorymodel "github.com/aykokindwork/financier_tracker/internal/features/category/model"
	"github.com/aykokindwork/financier_tracker/internal/platform/testutil"
)

type noRules struct{}

func (noRules) ListByUserID(context.Context, int64) (map[categorymodel.RuleKey]categorymodel.Category, error) {
	return nil, nil
}

type fakeKaspiCategories struct{ listCategories }

func (fakeKaspiCategories) Ensure(
	_ context.Context, _ int64, want []categorymodel.Category,
) (map[string]categorymodel.Category, error) {
	out := map[string]categorymodel.Category{}
	for i, c := range want {
		c.ID = int64(i + 1)
		out[c.Name] = c
	}

	return out, nil
}

func TestKaspiImport_Spans(t *testing.T) {
	spans := tracetest.NewSpanRecorder()
	old := otel.GetTracerProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(spans)))
	t.Cleanup(func() { otel.SetTracerProvider(old) })

	svc := NewKaspiImportService(
		&fakeImportRepo{existing: map[string]string{}},
		fakeAccounts{1: {ID: 1, UserID: owner, Currency: "KZT"}},
		fakeKaspiCategories{}, noRules{}, 500, 1)
	file := testutil.BuildPDF(testutil.KaspiStatement())
	rctx, request := otel.Tracer("test").Start(ctx, "request")
	_, err := svc.Import(rctx, owner, 1, bytes.NewReader(file), int64(len(file)))
	request.End()
	require.NoError(t, err)

	got := map[string][]attribute.KeyValue{}
	for _, s := range spans.Ended() {
		if s.Name() == "request" {
			continue
		}

		require.Equal(t, request.SpanContext().SpanID(), s.Parent().SpanID(), s.Name())
		got[s.Name()] = s.Attributes()
	}

	require.Equal(t, map[string][]attribute.KeyValue{
		"kaspi.parse": {
			attribute.Int("file.bytes", len(file)), attribute.Int("operations", 4),
			attribute.Int("pending", 1), attribute.Int("failed", 0),
		},
		"kaspi.classify":      {attribute.Int("operations", 4)},
		"import.insert_batch": {attribute.Int("rows", 4), attribute.Int("inserted", 4), attribute.Int("skipped", 0)},
	}, got)
}
