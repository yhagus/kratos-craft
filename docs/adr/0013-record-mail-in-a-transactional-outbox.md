# Record mail in a transactional outbox

Committing an account before queuing verification mail can leave the account without a delivery request during a Redis outage. Save the pending mail and the associated business change in one database transaction across all persistence options. A dispatcher retries the handoff to Redis after recovery.

Delivery can repeat if a process stops after sending but before recording completion. Workers must guard against duplicates and skip stale links. Protect sensitive payloads at rest, remove them promptly and keep only sanitized failure metadata for diagnostics.

Queue only the stable outbox event ID. Encrypt sensitive content with a dedicated key separate from JWT signing. Workers claim events exclusively, check delivery and link validity, and decrypt just before sending. Erase sensitive content after success or expiry. A crash after SMTP acceptance can still produce a duplicate under at-least-once processing.
