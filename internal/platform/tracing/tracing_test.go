package tracing

import (
	"context"
	"testing"

	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

func TestContinueKeepsTraceID(t *testing.T) {
	otel.SetTracerProvider(sdktrace.NewTracerProvider())

	ctx, parent := otel.Tracer("test").Start(context.Background(), "request")
	defer parent.End()

	tp := Inject(ctx)
	if tp == "" {
		t.Fatal("пустой traceparent")
	}

	// context.Background: имитируем consumer, у которого нет ctx запроса
	child, end := Continue(context.Background(), tp, "consume")
	defer end(nil)

	got := trace.SpanContextFromContext(child).TraceID()
	want := parent.SpanContext().TraceID()
	if got != want {
		t.Fatalf("trace_id: got %s, want %s", got, want)
	}
}
