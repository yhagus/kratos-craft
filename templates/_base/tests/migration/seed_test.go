package migration_test

import (
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/alexedwards/argon2id"
	"github.com/google/uuid"

	"example.com/starter/internal/conf"
	"example.com/starter/tests/support"
)

const adminGrants = "roles:create,roles:delete,roles:read,roles:update,sessions:read,sessions:revoke,users:create,users:delete,users:read,users:update"

// adminPassword is the password the suite seeds the administrator with.
const adminPassword = "test-admin-secret"

func testSeed(t *testing.T, run func(string) string) {
	t.Helper()
	cfg, err := conf.Load()
	if err != nil {
		t.Fatal(err)
	}
	state := support.OpenState(t, cfg)
	state.InsertRole(t, "01930000-0000-7000-8000-000000000001", "admin")
	if err := exec.CommandContext(t.Context(), "make", "db-seed").Run(); err == nil {
		t.Fatal("seed promoted an existing custom role")
	}
	state.DeleteRole(t, "admin")
	type identity struct{ admin, user, member, digest string }
	seed := func() identity {
		t.Helper()
		if strings.Contains(run("db-seed"), adminPassword) {
			t.Fatal("seed logged password")
		}
		admin, okAdmin := state.Role(t, "admin")
		member, okMember := state.Role(t, "user")
		u, okUser := state.User(t, "admin@example.test")
		if !okAdmin || !okMember || !okUser || !admin.IsSystem || !member.IsSystem || !u.EmailVerified || !slices.Contains(u.RoleIDs, admin.ID) {
			t.Fatalf("seed left admin role %+v, user role %+v, administrator %+v", admin, member, u)
		}
		got := identity{admin: admin.ID, user: member.ID, member: u.ID, digest: u.PasswordDigest}
		for _, id := range []string{got.admin, got.user, got.member} {
			if uuid.MustParse(id).Version() != 7 {
				t.Fatal("expected UUIDv7")
			}
		}
		if grants := strings.Join(admin.Permissions, ","); grants != adminGrants {
			t.Fatalf("unexpected grants %q", grants)
		}
		return got
	}
	first := seed()
	match, err := argon2id.ComparePasswordAndHash(adminPassword, first.digest)
	if err != nil || !match || !strings.HasPrefix(first.digest, "$argon2id$") || strings.Contains(first.digest, adminPassword) {
		t.Fatal("invalid password digest")
	}
	if member, _ := state.Role(t, "user"); len(member.Permissions) != 0 {
		t.Fatal("user role should start without grants")
	}
	state.ReplaceGrants(t, "admin")
	state.ReplaceGrants(t, "user", "users:read")
	state.InsertUser(t, support.User{ID: "01930000-0000-7000-8000-000000000002", Email: "other@example.test", Name: "Other", PasswordDigest: first.digest})
	state.SetEmailVerified(t, "admin@example.test", false)
	if seed() != first {
		t.Fatal("seed changed IDs or password")
	}
	other, _ := state.User(t, "other@example.test")
	member, _ := state.Role(t, "user")
	if other.Name != "Other" || other.EmailVerified || len(other.RoleIDs) != 0 || !slices.Equal(member.Permissions, []string{"users:read"}) {
		t.Fatal("seed changed unrelated data")
	}
}
