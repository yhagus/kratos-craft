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

func Permissions() []string {
	return []string{
		"users:read", "users:create", "users:update", "users:delete",
		"roles:read", "roles:create", "roles:update", "roles:delete",
		"sessions:read", "sessions:revoke",
	}
}

type SeedStore interface {
	WithSeedTransaction(context.Context, func(SeedWriter) error) error
}

type SeedWriter interface {
	EnsureSystemRole(Role) (string, error)
	ReplaceGrants(string, []string) error
	EnsureAdministrator(User, string) error
}

func Seed(ctx context.Context, store SeedStore, email, password string) error {
	digest, err := argon2id.CreateHash(password, argon2id.DefaultParams)
	if err != nil {
		return err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	admin := User{ID: id.String(), Email: NormalizeEmail(email), Name: "Administrator", PasswordDigest: digest, EmailVerified: true}
	return store.WithSeedTransaction(ctx, func(tx SeedWriter) error {
		for _, name := range []string{"user", "admin"} {
			roleID, err := uuid.NewV7()
			if err != nil {
				return err
			}
			existingID, err := tx.EnsureSystemRole(Role{ID: roleID.String(), Name: name, IsSystem: true})
			if err != nil {
				return err
			}
			if name == "admin" {
				if err := tx.ReplaceGrants(existingID, Permissions()); err != nil {
					return err
				}
				return tx.EnsureAdministrator(admin, existingID)
			}
		}
		return nil
	})
}
