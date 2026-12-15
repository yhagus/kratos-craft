package migration_test

import (
	"os/exec"
	"strings"
	"testing"

	"github.com/alexedwards/argon2id"
	"github.com/google/uuid"

	"example.com/starter/internal/conf"
	"example.com/starter/internal/data"
)

func testSeed(t *testing.T, run func(string) string) {
	t.Helper()
	cfg, err := conf.Load()
	if err != nil {
		t.Fatal(err)
	}
	db, err := data.Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	execute := func(query string) {
		t.Helper()
		if _, err := db.ExecContext(t.Context(), query); err != nil {
			t.Fatal(err)
		}
	}
	execute("INSERT INTO roles(id,name) VALUES ('01930000-0000-7000-8000-000000000001','admin')")
	if err := exec.CommandContext(t.Context(), "make", "db-seed").Run(); err == nil {
		t.Fatal("seed promoted an existing custom role")
	}
	execute("DELETE FROM roles WHERE name='admin'")
	type identity struct{ admin, user, member, digest string }
	seed := func() identity {
		t.Helper()
		if strings.Contains(run("db-seed"), cfg.SeedAdminPassword) {
			t.Fatal("seed logged password")
		}
		var got identity
		err := db.QueryRowContext(t.Context(), `
 SELECT a.id,r.id,u.id,u.password_digest FROM users u
 JOIN user_roles m ON u.id=m.user_id JOIN roles a ON a.id=m.role_id
 CROSS JOIN roles r
 WHERE u.email='admin@example.test' AND u.email_verified
 AND a.name='admin' AND a.is_system AND r.name='user' AND r.is_system`).Scan(&got.admin, &got.user, &got.member, &got.digest)
		if err != nil {
			t.Fatal(err)
		}
		for _, id := range []string{got.admin, got.user, got.member} {
			if uuid.MustParse(id).Version() != 7 {
				t.Fatal("expected UUIDv7")
			}
		}
		var grants string
		if err := db.QueryRowContext(t.Context(), "SELECT string_agg(permission, ',' ORDER BY permission) FROM role_permissions WHERE role_id=$1", got.admin).Scan(&grants); err != nil {
			t.Fatal(err)
		}
		if grants != "roles:create,roles:delete,roles:read,roles:update,sessions:read,sessions:revoke,users:create,users:delete,users:read,users:update" {
			t.Fatalf("unexpected grants %q", grants)
		}
		return got
	}
	first := seed()
	match, err := argon2id.ComparePasswordAndHash(cfg.SeedAdminPassword, first.digest)
	if err != nil || !match || !strings.HasPrefix(first.digest, "$argon2id$") || strings.Contains(first.digest, cfg.SeedAdminPassword) {
		t.Fatal("invalid password digest")
	}
	var count int
	if err := db.QueryRowContext(t.Context(), "SELECT count(*) FROM role_permissions WHERE role_id=$1", first.user).Scan(&count); err != nil || count != 0 {
		t.Fatal("user role should start without grants")
	}
	execute("DELETE FROM role_permissions")
	execute("INSERT INTO role_permissions SELECT id,'users:read' FROM roles WHERE name='user'")
	execute("INSERT INTO users(id,email,name,password_digest) SELECT '01930000-0000-7000-8000-000000000002','other@example.test','Other',password_digest FROM users")
	execute("UPDATE users SET email_verified=false WHERE email='admin@example.test'")
	if seed() != first {
		t.Fatal("seed changed IDs or password")
	}
	if err := db.QueryRowContext(t.Context(), `
 SELECT count(*) FROM users CROSS JOIN role_permissions
 WHERE email='other@example.test' AND name='Other' AND NOT email_verified
 AND role_id=$1 AND permission='users:read'`, first.user).Scan(&count); err != nil || count != 1 {
		t.Fatal("seed changed unrelated data")
	}
}
