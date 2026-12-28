package logx

import (
	"bytes"
	"context"
	"strings"
	"testing"

	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

func TestLoggerAddsTraceIDAfterWith(t *testing.T) {
	ctx, span := sdktrace.NewTracerProvider().Tracer("test").Start(context.Background(), "req")
	defer span.End()

	var buf bytes.Buffer
	New(&buf).With("component", "test").InfoContext(ctx, "hello")

	want := `"trace_id":"` + span.SpanContext().TraceID().String() + `"`
	if !strings.Contains(buf.String(), want) {
		t.Fatalf("нет %s в %s", want, buf.String())
	}
}
