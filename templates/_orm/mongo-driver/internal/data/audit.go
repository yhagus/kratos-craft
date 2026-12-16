package data

import (
	"context"
	"time"

	"example.com/starter/internal/biz"
)

// auditEvent is a security event. Empty fields are left out.
type auditEvent struct {
	ID         string         `bson:"_id"`
	OccurredAt time.Time      `bson:"occurredAt"`
	Action     string         `bson:"action"`
	Outcome    string         `bson:"outcome"`
	Reason     string         `bson:"reason,omitempty"`
	ActorID    string         `bson:"actorId,omitempty"`
	SessionID  string         `bson:"sessionId,omitempty"`
	TargetType string         `bson:"targetType,omitempty"`
	TargetID   string         `bson:"targetId,omitempty"`
	IP         string         `bson:"ip,omitempty"`
	RequestID  string         `bson:"requestId,omitempty"`
	TraceID    string         `bson:"traceId,omitempty"`
	Details    map[string]any `bson:"details"`
}

// AppendAudit stores e.
func (s *Store) AppendAudit(ctx context.Context, e biz.AuditEvent) error {
	details := e.Details
	if details == nil {
		details = map[string]any{}
	}
	_, err := s.collection(auditEventsCollection).InsertOne(ctx, auditEvent{
		ID: e.ID, OccurredAt: e.OccurredAt, Action: string(e.Action), Outcome: string(e.Outcome),
		Reason: e.Reason, ActorID: e.ActorID, SessionID: e.SessionID, TargetType: e.TargetType, TargetID: e.TargetID,
		IP: e.IP, RequestID: e.RequestID, TraceID: e.TraceID, Details: details,
	})
	return err
}
