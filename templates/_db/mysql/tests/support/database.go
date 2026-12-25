// Package support starts the database the feature tests run against and
// reaches the stored state they cannot observe through public interfaces.
// Every database layer supplies this package with the same API, so the
// shared suite runs unchanged on each of them.
package support

import (
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tc "github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/mysql"

	"example.com/starter/internal/biz"
	"example.com/starter/internal/conf"
	"example.com/starter/internal/data"
)

const password = "test-mysql-secret"

// Database is an empty database server that lives as long as one test.
type Database struct {
	// Container runs the server. Pause it to simulate an outage.
	Container tc.Container
	// Env holds the settings that point the application at the server.
	Env map[string]string
}

// StartDatabase starts a database server and removes it when t ends.
func StartDatabase(t *testing.T) Database {
	t.Helper()
	ctx := t.Context()
	db, err := mysql.Run(ctx, "mysql:8.4",
		mysql.WithUsername("starter"),
		mysql.WithDatabase("starter"),
		mysql.WithPassword(password),
	)
	tc.CleanupContainer(t, db)
	if err != nil {
		t.Fatal(err)
	}
	addr, err := db.PortEndpoint(ctx, "3306/tcp", "")
	if err != nil {
		t.Fatal(err)
	}
	return Database{Container: db, Env: map[string]string{
		"DB_ADDR": addr, "DB_PASSWORD": password, "DB_NAME": "starter", "DB_USER": "starter", "DB_SSLMODE": "disable",
	}}
}

// LatestMigration returns the newest migration as `make db-status` names
// it. Call it from the project root.
func LatestMigration(t *testing.T) string {
	t.Helper()
	migrations, err := filepath.Glob("migrations/*.sql")
	if err != nil || len(migrations) == 0 {
		t.Fatalf("no migrations: %v", err)
	}
	return filepath.Base(migrations[len(migrations)-1])
}

func open(t *testing.T, cfg *conf.Config) *sql.DB {
	t.Helper()
	pool, err := data.Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pool.Close() })
	return pool
}

// State reads and adjusts stored records directly, for checks and fixtures
// that public interfaces do not offer.
type State struct{ db *sql.DB }

// OpenState connects to the configured database until t ends.
func OpenState(t *testing.T, cfg *conf.Config) *State {
	t.Helper()
	return &State{db: open(t, cfg)}
}

func (s *State) exec(t *testing.T, query string, args ...any) {
	t.Helper()
	if _, err := s.db.ExecContext(t.Context(), query, args...); err != nil {
		t.Fatal(err)
	}
}

// Now returns the database clock.
func (s *State) Now(t *testing.T) time.Time {
	t.Helper()
	var now time.Time
	if err := s.db.QueryRowContext(t.Context(), "SELECT CURRENT_TIMESTAMP(6)").Scan(&now); err != nil {
		t.Fatal(err)
	}
	return now
}

// User is a stored account.
type User struct {
	ID, Email, Name, PasswordDigest string
	EmailVerified                   bool
	// RoleIDs lists the assigned roles in ID order.
	RoleIDs []string
}

// InsertUser stores u without roles.
func (s *State) InsertUser(t *testing.T, u User) {
	t.Helper()
	s.exec(t, "INSERT INTO users(id, email, name, password_digest, email_verified) VALUES (?, ?, ?, ?, ?)",
		u.ID, u.Email, u.Name, u.PasswordDigest, u.EmailVerified)
}

// User returns the account stored under email.
func (s *State) User(t *testing.T, email string) (User, bool) {
	t.Helper()
	var u User
	var roles sql.NullString
	err := s.db.QueryRowContext(t.Context(), `SELECT id, email, name, password_digest, email_verified,
		(SELECT GROUP_CONCAT(role_id ORDER BY role_id SEPARATOR ',') FROM user_roles WHERE user_id = users.id)
		FROM users WHERE email = ?`, email).Scan(&u.ID, &u.Email, &u.Name, &u.PasswordDigest, &u.EmailVerified, &roles)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, false
	}
	if err != nil {
		t.Fatal(err)
	}
	u.RoleIDs = split(roles)
	return u, true
}

// SetEmailVerified marks the account stored under email.
func (s *State) SetEmailVerified(t *testing.T, email string, verified bool) {
	t.Helper()
	s.exec(t, "UPDATE users SET email_verified = ? WHERE email = ?", verified, email)
}

// Role is a stored role.
type Role struct {
	ID       string
	IsSystem bool
	// Permissions lists the grants in name order.
	Permissions []string
}

// InsertRole stores a custom role without grants.
func (s *State) InsertRole(t *testing.T, id, name string) {
	t.Helper()
	s.exec(t, "INSERT INTO roles(id, name) VALUES (?, ?)", id, name)
}

// DeleteRole removes the role named name.
func (s *State) DeleteRole(t *testing.T, name string) {
	t.Helper()
	s.exec(t, "DELETE FROM roles WHERE name = ?", name)
}

// Role returns the role named name.
func (s *State) Role(t *testing.T, name string) (Role, bool) {
	t.Helper()
	var r Role
	var grants sql.NullString
	err := s.db.QueryRowContext(t.Context(), `SELECT id, is_system,
		(SELECT GROUP_CONCAT(permission ORDER BY permission SEPARATOR ',') FROM role_permissions WHERE role_id = roles.id)
		FROM roles WHERE name = ?`, name).Scan(&r.ID, &r.IsSystem, &grants)
	if errors.Is(err, sql.ErrNoRows) {
		return Role{}, false
	}
	if err != nil {
		t.Fatal(err)
	}
	r.Permissions = split(grants)
	return r, true
}

// ReplaceGrants sets the permissions of the role named name.
func (s *State) ReplaceGrants(t *testing.T, name string, permissions ...string) {
	t.Helper()
	s.exec(t, "DELETE FROM role_permissions WHERE role_id = (SELECT id FROM roles WHERE name = ?)", name)
	for _, p := range permissions {
		s.exec(t, "INSERT INTO role_permissions(role_id, permission) SELECT id, ? FROM roles WHERE name = ?", p, name)
	}
}

// RefuseGrant makes the database reject new grants of permission, so a role
// change fails after its first writes. allow lifts the refusal.
func (s *State) RefuseGrant(t *testing.T, permission string) (allow func()) {
	t.Helper()
	// MySQL checks stored rows too, so the admin role keeps its grant.
	admin, _ := s.Role(t, "admin")
	s.exec(t, "ALTER TABLE role_permissions ADD CONSTRAINT refused_grant CHECK (permission <> '"+permission+"' OR role_id = '"+admin.ID+"')")
	return func() {
		t.Helper()
		s.exec(t, "ALTER TABLE role_permissions DROP CHECK refused_grant")
	}
}

// BreakProfiles makes the database fail every read of an account's profile,
// the last step of a registration, so it fails after it recorded its mail.
// Call repair to end the fault.
func (s *State) BreakProfiles(t *testing.T) (repair func()) {
	t.Helper()
	s.exec(t, "ALTER TABLE role_permissions RENAME TO hidden_permissions")
	return func() {
		t.Helper()
		s.exec(t, "ALTER TABLE hidden_permissions RENAME TO role_permissions")
	}
}

// RefuseMail makes the database reject new outbox events, so a change that
// records mail fails. Call allow to end the refusal.
func (s *State) RefuseMail(t *testing.T) (allow func()) {
	t.Helper()
	// Events already stored are older and stay valid.
	s.exec(t, "ALTER TABLE outbox_events ADD CONSTRAINT refused_mail CHECK (created_at < '"+time.Now().UTC().Format("2006-01-02 15:04:05.000000")+"')")
	return func() {
		t.Helper()
		s.exec(t, "ALTER TABLE outbox_events DROP CHECK refused_mail")
	}
}

// BackdateSession moves the session's creation age into the past.
func (s *State) BackdateSession(t *testing.T, id string, age time.Duration) {
	t.Helper()
	s.exec(t, "UPDATE sessions SET created_at = CURRENT_TIMESTAMP(6) - INTERVAL ? MICROSECOND WHERE id = ?", age.Microseconds(), id)
}

// ExpireSession ends the session's lifetime.
func (s *State) ExpireSession(t *testing.T, id string) {
	t.Helper()
	s.exec(t, "UPDATE sessions SET expires_at = CURRENT_TIMESTAMP(6) - INTERVAL 1 SECOND WHERE id = ?", id)
}

// ExpireTokens ends the lifetime of every single-use token with purpose.
func (s *State) ExpireTokens(t *testing.T, purpose biz.TokenPurpose) {
	t.Helper()
	s.exec(t, "UPDATE verification_tokens SET expires_at = CURRENT_TIMESTAMP(6) - INTERVAL 1 SECOND WHERE purpose = ?", string(purpose))
}

// TokenExpiry returns when the pending single-use token with purpose for the
// account under email expires.
func (s *State) TokenExpiry(t *testing.T, email string, purpose biz.TokenPurpose) time.Time {
	t.Helper()
	var at time.Time
	err := s.db.QueryRowContext(t.Context(), `SELECT expires_at FROM verification_tokens
		JOIN users ON users.id = user_id WHERE email = ? AND purpose = ?`, email, string(purpose)).Scan(&at)
	if err != nil {
		t.Fatal(err)
	}
	return at
}

// OutboxEvent is the stored delivery state of one mail.
type OutboxEvent struct {
	State     string
	Attempts  int
	LastError string
	// Payload is the encrypted content, nil once erased.
	Payload                []byte
	AvailableAt, UpdatedAt time.Time
}

// OutboxEvent returns the event stored under id.
func (s *State) OutboxEvent(t *testing.T, id string) (OutboxEvent, bool) {
	t.Helper()
	var e OutboxEvent
	var lastError sql.NullString
	err := s.db.QueryRowContext(t.Context(), `SELECT state, attempts, last_error, payload, available_at, updated_at
		FROM outbox_events WHERE id = ?`, id).Scan(&e.State, &e.Attempts, &lastError, &e.Payload, &e.AvailableAt, &e.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return OutboxEvent{}, false
	}
	if err != nil {
		t.Fatal(err)
	}
	e.LastError = lastError.String
	return e, true
}

// LatestOutboxEvent returns the ID of the outbox event recorded last. IDs
// are UUIDv7, so they sort in recording order.
func (s *State) LatestOutboxEvent(t *testing.T) string {
	t.Helper()
	var id string
	if err := s.db.QueryRowContext(t.Context(), "SELECT id FROM outbox_events ORDER BY id DESC LIMIT 1").Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// MakeOutboxDue makes a pending retry due now instead of after its backoff.
func (s *State) MakeOutboxDue(t *testing.T, id string) {
	t.Helper()
	s.exec(t, "UPDATE outbox_events SET available_at = CURRENT_TIMESTAMP(6) WHERE id = ? AND state = 'pending'", id)
}

// LoseHandoff backdates the queued event's handoff by an hour, as if the
// queue had lost its task. The task itself stays, so the next handoff
// duplicates it.
func (s *State) LoseHandoff(t *testing.T, id string) {
	t.Helper()
	s.exec(t, "UPDATE outbox_events SET queued_at = CURRENT_TIMESTAMP(6) - INTERVAL 1 HOUR WHERE id = ? AND state = 'queued'", id)
}

// ExpireClaim ends the claim a worker holds on the event, as if the worker
// had stopped long ago.
func (s *State) ExpireClaim(t *testing.T, id string) {
	t.Helper()
	s.exec(t, "UPDATE outbox_events SET claimed_until = CURRENT_TIMESTAMP(6) - INTERVAL 1 SECOND WHERE id = ? AND state = 'processing'", id)
}

// AuditEvent is a stored audit record with empty strings for NULL.
type AuditEvent struct {
	Action, Outcome, Reason, Actor, Session, TargetType, Target, IP, RequestID, TraceID string
	// Details is the JSON object of safe values.
	Details string
}

// AuditEvents returns the audit records that occurred since since, oldest first.
func (s *State) AuditEvents(t *testing.T, since time.Time) []AuditEvent {
	t.Helper()
	rows, err := s.db.QueryContext(t.Context(), `SELECT action, outcome, coalesce(reason, ''),
		coalesce(actor_id, ''), coalesce(session_id, ''), coalesce(target_type, ''),
		coalesce(target_id, ''), coalesce(ip, ''), coalesce(request_id, ''), coalesce(trace_id, ''), CAST(details AS CHAR)
		FROM audit_events WHERE occurred_at >= ? ORDER BY occurred_at, id`, since)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []AuditEvent
	for rows.Next() {
		var e AuditEvent
		if err := rows.Scan(&e.Action, &e.Outcome, &e.Reason, &e.Actor, &e.Session, &e.TargetType,
			&e.Target, &e.IP, &e.RequestID, &e.TraceID, &e.Details); err != nil {
			t.Fatal(err)
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func split(list sql.NullString) []string {
	if !list.Valid || list.String == "" {
		return nil
	}
	return strings.Split(list.String, ",")
}
