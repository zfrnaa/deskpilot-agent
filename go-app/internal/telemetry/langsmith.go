package telemetry

import (
	"context"
	"os"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.26.0"
)

// InitLangSmith configures OpenTelemetry to export traces directly to LangSmith's
// native OTLP endpoint (https://api.smith.langchain.com/otel/v1/traces).
// If LANGSMITH_API_KEY is not set, it returns a no-op shutdown function.
func InitLangSmith(ctx context.Context) (func(context.Context) error, bool, error) {
	apiKey := os.Getenv("LANGSMITH_API_KEY")
	if apiKey == "" {
		return func(context.Context) error { return nil }, false, nil
	}

	project := os.Getenv("LANGSMITH_PROJECT")
	if project == "" {
		project = "deskpilot"
	}

	exporter, err := otlptracehttp.New(ctx,
		otlptracehttp.WithEndpoint("api.smith.langchain.com"),
		otlptracehttp.WithURLPath("/otel/v1/traces"),
		otlptracehttp.WithHeaders(map[string]string{
			"x-api-key":         apiKey,
			"Langsmith-Project": project,
		}),
	)
	if err != nil {
		return func(context.Context) error { return nil }, false, err
	}

	res, err := resource.New(ctx,
		resource.WithAttributes(
			semconv.ServiceName("deskpilot"),
		),
	)
	if err != nil {
		res = resource.Default()
	}

	tp := sdktrace.NewTracerProvider(
		sdktrace.WithBatcher(exporter),
		sdktrace.WithResource(res),
	)
	otel.SetTracerProvider(tp)

	return tp.Shutdown, true, nil
}
