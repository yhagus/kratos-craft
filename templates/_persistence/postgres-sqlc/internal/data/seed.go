package data

import (
	"context"
	"errors"

	"example.com/starter/internal/biz"
	"example.com/starter/internal/data/sqlcdb"
)

type seedWriter struct{ roleWriter }

func (s *Store) WithSeedTransaction(ctx context.Context, fn func(biz.SeedWriter) error) error {
	return s.inTx(ctx, func(q *sqlcdb.Queries) error {
		return fn(seedWriter{roleWriter{ctx, q}})
	})
}

func (w seedWriter) EnsureSystemRole(r biz.Role) (string, error) {
	inserted, err := w.q.InsertSystemRole(w.ctx, sqlcdb.InsertSystemRoleParams{ID: r.ID, Name: r.Name, IsSystem: r.IsSystem})
	if err != nil || inserted == 1 {
		return r.ID, err
	}
	return w.q.LockSystemRole(w.ctx, r.Name)
}

func (w seedWriter) EnsureAdministrator(u biz.User, roleID string) error {
	inserted, err := w.q.InsertSeedUser(w.ctx, sqlcdb.InsertSeedUserParams{ID: u.ID, Email: u.Email, Name: u.Name, PasswordDigest: u.PasswordDigest, EmailVerified: u.EmailVerified})
	if err != nil {
		return err
	}
	if inserted == 1 {
		return w.q.InsertUserRole(w.ctx, sqlcdb.InsertUserRoleParams{UserID: u.ID, RoleID: roleID})
	}
	// A pre-registered address must never receive administrator privileges.
	verified, err := w.q.VerifyAdministrator(w.ctx, sqlcdb.VerifyAdministratorParams{Email: u.Email, RoleID: roleID})
	if err != nil {
		return err
	}
	if verified == 0 {
		return errors.New("seed email belongs to a non-administrator")
	}
	return nil
}
