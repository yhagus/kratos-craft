package service

import (
	"context"
	"strings"

	"github.com/go-kratos/kratos/v3/transport"

	"example.com/starter/internal/biz"
)

// maxRequestID bounds a client-supplied request ID kept in audit records.
const maxRequestID = 128

// AuditContext returns the signed-in actor, client IP and request
// correlation of ctx for biz.Auditor.
func AuditContext(ctx context.Context) biz.AuditContext {
	out := biz.AuditContext{IP: ClientIP(ctx), RequestID: RequestID(ctx), TraceID: TraceID(ctx)}
	if id, ok := ctx.Value(identityKey{}).(biz.Identity); ok {
		out.ActorID, out.SessionID = id.Profile.ID, id.SessionID
	}
	return out
}

// RequestID returns the request's X-Request-ID header or gRPC metadata, or
// "" when it is absent, longer than 128 bytes or holds characters other
// than letters, digits and "-_.:", so it cannot forge log lines.
func RequestID(ctx context.Context) string {
	tr, ok := transport.FromServerContext(ctx)
	if !ok {
		return ""
	}
	id := tr.RequestHeader().Get("x-request-id")
	if len(id) > maxRequestID || strings.Trim(id, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_.:") != "" {
		return ""
	}
	return id
}

// TraceID returns the trace ID of the request's W3C traceparent header, or
// "" when it is absent or malformed.
func TraceID(ctx context.Context) string {
	tr, ok := transport.FromServerContext(ctx)
	if !ok {
		return ""
	}
	// version "-" trace-id "-" parent-id "-" flags
	parts := strings.Split(tr.RequestHeader().Get("traceparent"), "-")
	if len(parts) < 4 || len(parts[0]) != 2 || len(parts[1]) != 32 || !isLowerHex(parts[1]) || strings.Trim(parts[1], "0") == "" {
		return ""
	}
	return parts[1]
}

func isLowerHex(s string) bool {
	return strings.Trim(s, "0123456789abcdef") == ""
}
