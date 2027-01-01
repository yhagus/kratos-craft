package support

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"example.com/starter/internal/conf"
	"example.com/starter/internal/data"
)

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

// OutboxCount includes delivered events, whose payloads the worker erases.
func (s *State) OutboxCount(t *testing.T) int64 {
	t.Helper()
	var n int64
	if err := s.db.QueryRowContext(t.Context(), "SELECT COUNT(*) FROM outbox_events").Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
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

func split(list sql.NullString) []string {
	if !list.Valid || list.String == "" {
		return nil
	}
	return strings.Split(list.String, ",")
}
