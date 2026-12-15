package biz

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"slices"
	"time"

	"github.com/google/uuid"
)

// AuditAction names an audited security operation.
type AuditAction string

// Audited operations.
const (
	AuditLogin                AuditAction = "auth.login"
	AuditRefresh              AuditAction = "auth.refresh"
	AuditRefreshReuse         AuditAction = "auth.refresh_reuse"
	AuditAccessDenied         AuditAction = "auth.access_denied"
	AuditSessionRevoke        AuditAction = "session.revoke"
	AuditSessionRevokeOthers  AuditAction = "session.revoke_others"
	AuditPasswordChange       AuditAction = "password.change"
	AuditPasswordResetRequest AuditAction = "password.reset_request"
	AuditPasswordReset        AuditAction = "password.reset"
	AuditRoleCreate           AuditAction = "role.create"
	AuditRoleUpdate           AuditAction = "role.update"
	AuditRoleDelete           AuditAction = "role.delete"
	AuditUserCreate           AuditAction = "user.create"
	AuditUserUpdate           AuditAction = "user.update"
	AuditUserDelete           AuditAction = "user.delete"
)

// AuditOutcome says whether an audited operation succeeded.
type AuditOutcome string

const (
	AuditSuccess AuditOutcome = "success"
	AuditFailure AuditOutcome = "failure"
)

// Kinds of audit event targets.
const (
	TargetUser    = "user"
	TargetRole    = "role"
	TargetSession = "session"
)

// AuditContext is who made a request and how to find it in other telemetry.
// Every field may be empty.
type AuditContext struct {
	ActorID, SessionID, IP, RequestID, TraceID string
}

// AuditEvent records one security operation. It never holds credentials,
// raw tokens or links: Details carry only values such as permission names,
// role IDs, field names and counts.
type AuditEvent struct {
	ID         string
	OccurredAt time.Time
	Action     AuditAction
	Outcome    AuditOutcome
	// Reason is the failure code of a failed operation.
	Reason string
	AuditContext
	TargetType, TargetID string
	Details              map[string]any
}

// AuditStore keeps audit events for investigation.
type AuditStore interface {
	AppendAudit(ctx context.Context, e AuditEvent) error
}

// auditWriteTimeout bounds the store write that follows an audited operation.
const auditWriteTimeout = 5 * time.Second

// Auditor logs and stores audit events. A nil *Auditor records nothing.
type Auditor struct {
	Store AuditStore
	// Logger receives every event; nil means slog.Default().
	Logger *slog.Logger
	// Context reads the actor and request correlation of a request context.
	// It may be nil.
	Context func(context.Context) AuditContext
}

// Result records e with the outcome of err: success when err is nil,
// otherwise failure with err's failure code. Fields of e's AuditContext that
// are empty are filled from the request. Recording never fails the
// operation: a store error is logged.
func (a *Auditor) Result(ctx context.Context, e AuditEvent, err error) {
	if a == nil {
		return
	}
	e.Outcome = AuditSuccess
	if err != nil {
		e.Outcome, e.Reason = AuditFailure, failureCode(err)
	}
	a.record(ctx, e)
}

func (a *Auditor) record(ctx context.Context, e AuditEvent) {
	logger := a.Logger
	if logger == nil {
		logger = slog.Default()
	}
	id, err := uuid.NewV7()
	if err != nil {
		logger.ErrorContext(ctx, "audit event lost", "action", string(e.Action), "error", err)
		return
	}
	e.ID, e.OccurredAt = id.String(), time.Now().UTC()
	if a.Context != nil {
		e.AuditContext = fill(e.AuditContext, a.Context(ctx))
	}
	logger.LogAttrs(ctx, slog.LevelInfo, "audit", auditAttrs(e)...)
	if a.Store == nil {
		return
	}
	// Store the event even when the client has gone away.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), auditWriteTimeout)
	defer cancel()
	if err := a.Store.AppendAudit(ctx, e); err != nil {
		logger.ErrorContext(ctx, "audit event not stored", "audit_id", e.ID, "action", string(e.Action), "error", err)
	}
}

// fill returns own with its empty fields taken from request.
func fill(own, request AuditContext) AuditContext {
	pick := func(a, b string) string {
		if a != "" {
			return a
		}
		return b
	}
	return AuditContext{
		ActorID:   pick(own.ActorID, request.ActorID),
		SessionID: pick(own.SessionID, request.SessionID),
		IP:        pick(own.IP, request.IP),
		RequestID: pick(own.RequestID, request.RequestID),
		TraceID:   pick(own.TraceID, request.TraceID),
	}
}

// failureCode returns err's application failure code, hiding other errors'
// text, which may carry data.
func failureCode(err error) string {
	if f, ok := errors.AsType[Failure](err); ok {
		return string(f)
	}
	return "INTERNAL"
}

// auditAttrs lists e's non-empty fields as log attributes, leaving the
// request and trace IDs to the logger, which adds them from the context.
// Details form a group so the logger's redaction also applies to their keys.
func auditAttrs(e AuditEvent) []slog.Attr {
	attrs := []slog.Attr{slog.String("audit_id", e.ID), slog.String("action", string(e.Action)), slog.String("outcome", string(e.Outcome))}
	for _, f := range []struct{ key, value string }{
		{"reason", e.Reason}, {"actor_id", e.ActorID}, {"session_id", e.SessionID},
		{"target_type", e.TargetType}, {"target_id", e.TargetID}, {"ip", e.IP},
	} {
		if f.value != "" {
			attrs = append(attrs, slog.String(f.key, f.value))
		}
	}
	if len(e.Details) > 0 {
		var details []any
		for _, k := range slices.Sorted(maps.Keys(e.Details)) {
			details = append(details, slog.Any(k, e.Details[k]))
		}
		attrs = append(attrs, slog.Group("details", details...))
	}
	return attrs
}
