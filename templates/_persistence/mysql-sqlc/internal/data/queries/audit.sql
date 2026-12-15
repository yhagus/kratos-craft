-- name: InsertAuditEvent :exec
INSERT INTO audit_events (id, occurred_at, action, outcome, reason, actor_id, session_id,
    target_type, target_id, ip, request_id, trace_id, details)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);
