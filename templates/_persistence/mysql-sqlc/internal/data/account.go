package data

import (
	"context"
	"fmt"

	"example.com/starter/internal/biz"
	"example.com/starter/internal/data/sqlcdb"
)

// WithAccountTransaction runs fn in a transaction covering the account, its
// single-use tokens and its mail.
func (s *Store) WithAccountTransaction(ctx context.Context, fn func(biz.AccountWriter) error) error {
	return s.inTx(ctx, func(q *sqlcdb.Queries) error {
		return fn(accountWriter{outboxWriter{q}, tokenWriter{q}, q})
	})
}

type accountWriter struct {
	outboxWriter
	tokenWriter
	q *sqlcdb.Queries
}

func (w accountWriter) InsertUser(ctx context.Context, u biz.User, role string) error {
	err := w.q.InsertUser(ctx, sqlcdb.InsertUserParams{ID: u.ID, Email: u.Email, Name: u.Name, PasswordDigest: u.PasswordDigest, EmailVerified: u.EmailVerified})
	if err != nil {
		return userError(err)
	}
	added, err := w.q.AddUserRoleByName(ctx, sqlcdb.AddUserRoleByNameParams{UserID: u.ID, RoleName: role})
	if err != nil {
		return err
	}
	if added != 1 {
		return fmt.Errorf("role %q is missing: run make db-seed", role)
	}
	return nil
}

func (w accountWriter) LockUserByEmail(ctx context.Context, email string) (biz.User, bool, error) {
	return lookupUser(w.q.LockUserByEmail(ctx, email))
}

func (w accountWriter) LockUser(ctx context.Context, id string) (biz.User, bool, error) {
	return lookupUser(w.q.LockUser(ctx, id))
}

func (w accountWriter) SetPasswordDigest(ctx context.Context, userID, digest string) error {
	return w.q.SetPasswordDigest(ctx, sqlcdb.SetPasswordDigestParams{ID: userID, PasswordDigest: digest})
}

func (w accountWriter) RevokeSessions(ctx context.Context, userID, except string) ([]string, error) {
	if except == "" {
		return revokeUserSessions(ctx, w.q, userID)
	}
	ids, err := w.q.LockOtherSessions(ctx, sqlcdb.LockOtherSessionsParams{UserID: userID, ExceptID: except})
	return revokeLocked(ctx, w.q, ids, err)
}

func (w accountWriter) MarkEmailVerified(ctx context.Context, userID string) error {
	return w.q.MarkEmailVerified(ctx, userID)
}

func (w accountWriter) Profile(ctx context.Context, userID string) (biz.Profile, error) {
	return profile(ctx, w.q, userID)
}
