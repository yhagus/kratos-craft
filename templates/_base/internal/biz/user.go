package biz

import (
	"context"
	"strings"
	"time"

	"github.com/alexedwards/argon2id"
	"github.com/google/uuid"
)

type User struct {
	ID, Email, Name, PasswordDigest string
	EmailVerified                   bool
	CreatedAt, UpdatedAt            time.Time
}

func NormalizeEmail(email string) string { return strings.ToLower(strings.TrimSpace(email)) }

// Profile is a user with the roles assigned to it and the permissions they
// grant.
type Profile struct {
	User
	Roles       []Role
	Permissions []string
}

// SessionDenier ends sessions, as AuthUsecase does.
type SessionDenier interface {
	Deny(ctx context.Context, sessionID string) error
}

type UserRepo interface {
	Profile(context.Context, string) (Profile, error)
	ListUsers(context.Context, string, int, int) ([]Profile, int64, error)
	CreateUser(context.Context, User, []string) (Profile, error)
	UpdateUser(context.Context, string, UserPatch) (Profile, []string, error)
	DeleteUser(context.Context, string) ([]string, error)
}

type UserPatch struct {
	Email, Name    *string
	EmailVerified  *bool
	RoleIDs        *[]string
	PasswordDigest string
}

// newUser prepares u for storage under a new UUIDv7 with its email
// normalized and password hashed. Once the ID exists the result carries
// it, even when hashing fails, so the audit trail can name the target.
func newUser(u User, password string) (User, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return u, err
	}
	u.ID = id.String()
	u.Email = NormalizeEmail(u.Email)
	u.PasswordDigest, err = argon2id.CreateHash(password, argon2id.DefaultParams)
	return u, err
}

// hashPatchPassword stores the digest of password in patch when a new
// password is given.
func hashPatchPassword(patch *UserPatch, password *string) error {
	if password == nil {
		return nil
	}
	digest, err := argon2id.CreateHash(*password, argon2id.DefaultParams)
	if err != nil {
		return err
	}
	patch.PasswordDigest = digest
	return nil
}

// denySessions ends the sessions with the given IDs, as after a user's
// password or roles change or the user is deleted.
func denySessions(ctx context.Context, sessions SessionDenier, ids []string) error {
	for _, id := range ids {
		if err := sessions.Deny(ctx, id); err != nil {
			return err
		}
	}
	return nil
}

// userPatchDetails names the fields patch changes for the audit trail,
// with the assigned role IDs but no other values.
func userPatchDetails(patch UserPatch, password bool) map[string]any {
	var changed []string
	for _, f := range []struct {
		name string
		set  bool
	}{{"email", patch.Email != nil}, {"name", patch.Name != nil}, {"email_verified", patch.EmailVerified != nil}, {"roles", patch.RoleIDs != nil}, {"password", password}} {
		if f.set {
			changed = append(changed, f.name)
		}
	}
	details := map[string]any{"changed": changed}
	if patch.RoleIDs != nil {
		details["role_ids"] = *patch.RoleIDs
	}
	return details
}
