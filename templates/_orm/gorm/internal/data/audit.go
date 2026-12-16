package data

import (
	"context"
	"encoding/json"
	"time"

	"example.com/starter/internal/biz"
)

type auditEvent struct {
	ID         string
	OccurredAt time.Time
	Action     string
	Outcome    string
	Reason     *string
	ActorID    *string
	SessionID  *string
	TargetType *string
	TargetID   *string
	IP         *string
	RequestID  *string
	TraceID    *string
	Details    string
}

// AppendAudit stores e. Empty fields are stored as NULL.
func (s *Store) AppendAudit(ctx context.Context, e biz.AuditEvent) error {
	details := []byte("{}")
	if len(e.Details) > 0 {
		var err error
		if details, err = json.Marshal(e.Details); err != nil {
			return err
		}
	}
	return s.db.WithContext(ctx).Create(&auditEvent{
		ID: e.ID, OccurredAt: e.OccurredAt, Action: string(e.Action), Outcome: string(e.Outcome),
		Reason: optional(e.Reason), ActorID: optional(e.ActorID), SessionID: optional(e.SessionID),
		TargetType: optional(e.TargetType), TargetID: optional(e.TargetID), IP: optional(e.IP),
		RequestID: optional(e.RequestID), TraceID: optional(e.TraceID), Details: string(details),
	}).Error
}

// optional maps an empty string to NULL.
func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
