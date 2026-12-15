package data

import (
	"context"

	"example.com/starter/internal/biz"
	"example.com/starter/internal/data/sqlcdb"
)

func userEntity(row sqlcdb.User) biz.User {
	return biz.User{ID: row.ID, Name: row.Name, Email: row.Email, EmailVerified: row.EmailVerified,
		PasswordDigest: row.PasswordDigest, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt}
}

func sessionEntity(row sqlcdb.Session) biz.Session {
	return biz.Session{ID: row.ID, UserID: row.UserID, UserAgent: row.UserAgent, IP: row.IP,
		CreatedAt: row.CreatedAt, LastUsedAt: row.LastUsedAt, ExpiresAt: row.ExpiresAt,
		RevokedAt: row.RevokedAt, RefreshDigest: row.RefreshDigest}
}

// lookupUser returns the zero user and found false when no row matched.
func lookupUser(row sqlcdb.User, err error) (biz.User, bool, error) {
	if noRows(err) {
		return biz.User{}, false, nil
	}
	if err != nil {
		return biz.User{}, false, err
	}
	return userEntity(row), true, nil
}

// Credentials returns the zero user when the email is unknown.
func (s *Store) Credentials(ctx context.Context, email string) (biz.User, error) {
	u, _, err := lookupUser(s.q.UserByEmail(ctx, email))
	return u, err
}

func (s *Store) Profile(ctx context.Context, id string) (biz.Profile, error) {
	return profile(ctx, s.q, id)
}

// Recheck credentials after Argon2id, serializing insertion with password changes and deletion.
func (s *Store) CreateSession(ctx context.Context, session biz.Session, expected biz.User) (bool, error) {
	var created bool
	err := s.inTx(ctx, func(q *sqlcdb.Queries) error {
		current, found, err := lookupUser(q.ShareUser(ctx, session.UserID))
		if err != nil {
			return err
		}
		// Verifying the email meanwhile cannot invalidate the checked credentials.
		unverified := expected.EmailVerified && !current.EmailVerified
		if !found || current.PasswordDigest != expected.PasswordDigest || current.Email != expected.Email || unverified {
			return nil
		}
		created = true
		return q.InsertSession(ctx, sqlcdb.InsertSessionParams{ID: session.ID, UserID: session.UserID,
			UserAgent: session.UserAgent, IP: session.IP, CreatedAt: session.CreatedAt, LastUsedAt: session.LastUsedAt,
			ExpiresAt: session.ExpiresAt, RevokedAt: session.RevokedAt, RefreshDigest: session.RefreshDigest})
	})
	return created, err
}

func (s *Store) ActiveSession(ctx context.Context, userID, sid string) (bool, error) {
	count, err := s.q.CountActiveSession(ctx, sqlcdb.CountActiveSessionParams{ID: sid, UserID: userID})
	return count == 1, err
}

func (s *Store) RevokeSession(ctx context.Context, userID, sid string) (bool, error) {
	revoked, err := s.q.RevokeSession(ctx, sqlcdb.RevokeSessionParams{ID: sid, UserID: userID})
	return revoked == 1, err
}

func (s *Store) RotateRefresh(ctx context.Context, digest []byte, rotate func(*biz.Session) error) (string, error) {
	var revoked string
	err := s.inTx(ctx, func(q *sqlcdb.Queries) error {
		// Under READ COMMITTED a duplicate waits for the winner, then sees
		// its committed history in the next statement. Commit reuse revocation
		// before reporting the authentication failure.
		row, err := q.LockSessionByRefresh(ctx, digest)
		if noRows(err) {
			spent, err := q.LockSpentSession(ctx, digest)
			if noRows(err) {
				return nil
			}
			if err != nil {
				return err
			}
			revoked = spent
			return q.RevokeSessions(ctx, []string{spent})
		}
		if err != nil {
			return err
		}
		updated := sessionEntity(row)
		if err := rotate(&updated); err != nil {
			return err
		}
		if err := q.InsertSpentRefresh(ctx, sqlcdb.InsertSpentRefreshParams{SessionID: row.ID, Digest: digest}); err != nil {
			return err
		}
		return q.UpdateSessionRefresh(ctx, sqlcdb.UpdateSessionRefreshParams{ID: row.ID, RefreshDigest: updated.RefreshDigest,
			LastUsedAt: updated.LastUsedAt, ExpiresAt: updated.ExpiresAt})
	})
	return revoked, err
}

func (s *Store) Sessions(ctx context.Context, userID string) ([]biz.Session, error) {
	rows, err := s.q.ActiveSessions(ctx, userID)
	if err != nil {
		return nil, err
	}
	sessions := make([]biz.Session, len(rows))
	for i, row := range rows {
		sessions[i] = biz.Session{ID: row.ID, UserID: row.UserID, UserAgent: row.UserAgent, IP: row.IP,
			CreatedAt: row.CreatedAt, LastUsedAt: row.LastUsedAt, ExpiresAt: row.ExpiresAt, RevokedAt: row.RevokedAt}
	}
	return sessions, nil
}

func (s *Store) RevokeOtherSessions(ctx context.Context, userID, except string) ([]string, error) {
	var revoked []string
	err := s.inTx(ctx, func(q *sqlcdb.Queries) error {
		ids, err := q.LockOtherSessions(ctx, sqlcdb.LockOtherSessionsParams{UserID: userID, ExceptID: except})
		revoked, err = revokeLocked(ctx, q, ids, err)
		return err
	})
	return revoked, err
}

// revokeUserSessions revokes every live session of the user and returns
// their IDs. Call it inside a transaction.
func revokeUserSessions(ctx context.Context, q *sqlcdb.Queries, userID string) ([]string, error) {
	ids, err := q.LockUserSessions(ctx, userID)
	return revokeLocked(ctx, q, ids, err)
}

// revokeLocked revokes the sessions a locking read returned, standing in for
// the UPDATE ... RETURNING MySQL lacks. The rows stay locked until the
// transaction ends.
func revokeLocked(ctx context.Context, q *sqlcdb.Queries, ids []string, err error) ([]string, error) {
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	return ids, q.RevokeSessions(ctx, ids)
}
