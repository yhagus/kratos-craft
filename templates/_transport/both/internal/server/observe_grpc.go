package server

import (
	"context"
	"log/slog"
	"time"

	"github.com/go-kratos/kratos/v3/middleware"
	"github.com/go-kratos/kratos/v3/transport"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	otelcodes "go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"example.com/starter/internal/telemetry"
)

// rpc observes gRPC requests. It runs outermost, so it sees the status that
// rpcErrors maps each error to.
func (o Observer) rpc(next middleware.Handler) middleware.Handler {
	return func(ctx context.Context, req any) (any, error) {
		started := time.Now()
		tr, _ := transport.FromServerContext(ctx)
		operation := tr.Operation()
		id := telemetry.AcceptRequestID(tr.RequestHeader().Get(requestIDHeader))
		tr.ReplyHeader().Set(requestIDHeader, id)
		ctx = otel.GetTextMapPropagator().Extract(ctx, tr.RequestHeader())
		ctx = telemetry.WithRequestID(ctx, id)
		ctx, span := telemetry.Tracer().Start(ctx, operation, trace.WithSpanKind(trace.SpanKindServer),
			trace.WithAttributes(attribute.String("rpc.system", "grpc"), attribute.String("rpc.method", operation),
				attribute.String("request.id", id)))
		defer span.End()
		reply, err := next(ctx, req)

		code := status.Code(err)
		span.SetAttributes(attribute.Int("rpc.grpc.status_code", int(code)))
		outcome := rpcOutcome(code)
		if outcome == telemetry.OutcomeServerError {
			span.SetStatus(otelcodes.Error, code.String())
		}
		elapsed := time.Since(started)
		o.Metrics.RecordRequest("grpc", operation, code.String(), outcome, elapsed)
		slog.Log(ctx, accessLevel(operation, outcome), "request", "transport", "grpc", "operation", operation,
			"status", code.String(), "duration", elapsed)
		return reply, err
	}
}

// rpcOutcome classifies a gRPC status like the HTTP status it maps from.
func rpcOutcome(code codes.Code) string {
	switch code {
	case codes.OK:
		return telemetry.OutcomeSuccess
	case codes.Unknown, codes.DeadlineExceeded, codes.Unimplemented, codes.Internal, codes.Unavailable, codes.DataLoss:
		return telemetry.OutcomeServerError
	default:
		return telemetry.OutcomeClientError
	}
}
