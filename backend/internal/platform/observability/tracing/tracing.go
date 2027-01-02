package tracing

import (
	"context"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

var propagator = propagation.TraceContext{}

// Setup включает отправку спанов. Возвращает функцию, которая досылает остаток при остановке.
func Setup(ctx context.Context, endpoint, service string) (func(context.Context) error, error) {
	exp, err := otlptracehttp.New(ctx,
		otlptracehttp.WithEndpoint(endpoint),
		otlptracehttp.WithInsecure())
	if err != nil {
		return nil, err
	}

	tp := sdktrace.NewTracerProvider(
		sdktrace.WithBatcher(exp), // шлёт пачками в фоне, запрос не ждёт Jaeger
		sdktrace.WithResource(resource.NewSchemaless(attribute.String("service.name", service))),
	)
	otel.SetTracerProvider(tp)
	otel.SetTextMapPropagator(propagator)
	return tp.Shutdown, nil
}

// Inject превращает текущий спан из ctx в строку traceparent ("" если спана нет).
func Inject(ctx context.Context) string {
	c := propagation.MapCarrier{}
	propagator.Inject(ctx, c)
	return c["traceparent"]
}

// Extract кладёт в ctx родителя из строки traceparent.
func Extract(ctx context.Context, traceParent string) context.Context {
	return propagator.Extract(ctx, propagation.MapCarrier{"traceparent": traceParent})
}

// Start начинает спан: отдельный шаг внутри запроса. Функцию end вызывают, когда шаг закончен.
// В attrs передавайте только количества и размеры, без личных данных.
func Start(ctx context.Context, name string) (context.Context, func(err error, attrs ...attribute.KeyValue)) {
	ctx, span := otel.Tracer("finance").Start(ctx, name)
	return ctx, func(err error, attrs ...attribute.KeyValue) {
		span.SetAttributes(attrs...)
		if err != nil {
			span.RecordError(err)
			span.SetStatus(codes.Error, err.Error())
		}

		span.End()
	}
}

// Continue продолжает чужой трейс новым спаном. Без traceParent спан не создаётся.
func Continue(ctx context.Context, traceParent, name string) (context.Context, func(err error, attrs ...attribute.KeyValue)) {
	if traceParent == "" {
		return ctx, func(error, ...attribute.KeyValue) {}
	}

	ctx, span := otel.Tracer("finance").Start(Extract(ctx, traceParent), name)
	return ctx, func(err error, attrs ...attribute.KeyValue) {
		span.SetAttributes(attrs...)
		if err != nil {
			span.RecordError(err)
			span.SetStatus(codes.Error, err.Error())
		}

		span.End()
	}
}
