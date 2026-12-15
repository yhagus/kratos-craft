package service

import (
	"context"

	"go.opentelemetry.io/otel/trace"

	"example.com/starter/internal/biz"
	"example.com/starter/internal/telemetry"
)

// AuditContext returns the signed-in actor, client IP, request ID and trace
// ID of ctx for biz.Auditor.
func AuditContext(ctx context.Context) biz.AuditContext {
	out := biz.AuditContext{IP: ClientIP(ctx), RequestID: telemetry.RequestID(ctx)}
	if sc := trace.SpanContextFromContext(ctx); sc.IsValid() {
		out.TraceID = sc.TraceID().String()
	}
	if id, ok := ctx.Value(identityKey{}).(biz.Identity); ok {
		out.ActorID, out.SessionID = id.Profile.ID, id.SessionID
	}
	return out
}
