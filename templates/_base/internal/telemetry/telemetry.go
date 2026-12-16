// Package telemetry sets up trace export, metrics and the request identity
// that log lines, spans and metrics share.
package telemetry

import (
	"context"
	"log/slog"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

// instrumentation names the tracer that application spans come from.
const instrumentation = "example.com/starter/internal/telemetry"

// Telemetry owns the process's trace pipeline and metrics.
type Telemetry struct {
	Metrics  *Metrics
	provider *sdktrace.TracerProvider // nil when export is disabled
}

// New installs W3C trace context propagation and, when endpoint is set, an
// OTLP/HTTP trace exporter sending to endpoint/v1/traces as service. The
// exporter connects lazily, so no collector is needed to start. The standard
// OTEL_* variables tune sampling, batching and resource attributes. Call
// Shutdown before exit to flush pending spans.
func New(ctx context.Context, service, endpoint string) (*Telemetry, error) {
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(propagation.TraceContext{}, propagation.Baggage{}))
	otel.SetErrorHandler(otel.ErrorHandlerFunc(func(err error) {
		slog.Warn("telemetry export failed", "error", err)
	}))
	t := &Telemetry{Metrics: NewMetrics()}
	if endpoint == "" {
		return t, nil
	}
	exporter, err := otlptracehttp.New(ctx, otlptracehttp.WithEndpointURL(endpoint+"/v1/traces"))
	if err != nil {
		return nil, err
	}
	// Later detectors win, so OTEL_SERVICE_NAME overrides the default name.
	res, err := resource.New(ctx, resource.WithAttributes(attribute.String("service.name", service)),
		resource.WithFromEnv(), resource.WithTelemetrySDK())
	if err != nil {
		return nil, err
	}
	t.provider = sdktrace.NewTracerProvider(sdktrace.WithBatcher(exporter), sdktrace.WithResource(res))
	otel.SetTracerProvider(t.provider)
	return t, nil
}

// Shutdown flushes pending spans until ctx ends.
func (t *Telemetry) Shutdown(ctx context.Context) error {
	if t.provider == nil {
		return nil
	}
	return t.provider.Shutdown(ctx)
}

// Tracer returns the application tracer of the installed provider.
func Tracer() trace.Tracer { return otel.Tracer(instrumentation) }

// ShutdownTimeout bounds the final flush, so an unreachable collector cannot
// hold up exit.
const ShutdownTimeout = 5 * time.Second
