package data

import (
	"context"
	"encoding/json"

	"example.com/starter/internal/biz"
	"example.com/starter/internal/data/sqlcdb"
)

// AppendAudit stores e. Empty fields are stored as NULL.
func (s *Store) AppendAudit(ctx context.Context, e biz.AuditEvent) error {
	details := json.RawMessage("{}")
	if len(e.Details) > 0 {
		var err error
		if details, err = json.Marshal(e.Details); err != nil {
			return err
		}
	}
	return s.q.InsertAuditEvent(ctx, sqlcdb.InsertAuditEventParams{
		ID: e.ID, OccurredAt: e.OccurredAt, Action: string(e.Action), Outcome: string(e.Outcome),
		Reason: optional(e.Reason), ActorID: optional(e.ActorID), SessionID: optional(e.SessionID),
		TargetType: optional(e.TargetType), TargetID: optional(e.TargetID), IP: optional(e.IP),
		RequestID: optional(e.RequestID), TraceID: optional(e.TraceID), Details: details,
	})
}
