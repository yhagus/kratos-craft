package migrations

// all lists the migrations in the order they apply. The migrate command's
// create operation adds new ones to the end, so keep it a plain list whose
// names are string literals.
var all = []Migration{
	{Name: "00001_roles", Up: upRoles, Down: drop("roles")},
	{Name: "00002_users", Up: upUsers, Down: drop("users")},
	{Name: "00003_sessions", Up: upSessions, Down: drop("sessions")},
	{Name: "00004_spent_refresh_tokens", Up: upSpentRefreshTokens, Down: drop("spent_refresh_tokens")},
	{Name: "00005_outbox_events", Up: upOutboxEvents, Down: drop("outbox_events")},
	{Name: "00006_verification_tokens", Up: upVerificationTokens, Down: drop("verification_tokens")},
	{Name: "00007_audit_events", Up: upAuditEvents, Down: drop("audit_events")},
}
