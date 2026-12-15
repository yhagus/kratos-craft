package biz

import (
	"context"

	"github.com/alexedwards/argon2id"
	"github.com/google/uuid"
)

const (
	UnknownRole      Failure = "UNKNOWN_ROLE"
	CannotDeleteSelf Failure = "USER_CANNOT_DELETE_SELF"
)

type UserRepo interface {
	Profile(context.Context, string) (Profile, error)
	List(context.Context, string, int, int) ([]Profile, int64, error)
	Create(context.Context, User, []string) (Profile, error)
	Update(context.Context, string, UserPatch) (Profile, []string, error)
	Delete(context.Context, string) ([]string, error)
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
func denySessions(ctx context.Context, auth *AuthUseCase, ids []string) error {
	for _, id := range ids {
		if err := auth.Deny(ctx, id); err != nil {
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
