package data

import (
	"context"

	"example.com/starter/internal/biz"
	"example.com/starter/internal/data/sqlcdb"
)

// The PostgreSQL forms of the steps whose SQL differs between databases;
// the shared stores in internal/data call them.

func (w tokenWriter) TakeToken(ctx context.Context, purpose biz.TokenPurpose, digest []byte) (biz.OneTimeToken, bool, error) {
	row, err := w.q.TakeToken(ctx, sqlcdb.TakeTokenParams{Digest: digest, Purpose: string(purpose)})
	if noRows(err) {
		return biz.OneTimeToken{}, false, nil
	}
	if err != nil {
		return biz.OneTimeToken{}, false, err
	}
	return biz.OneTimeToken{Digest: row.Digest, UserID: row.UserID, Purpose: biz.TokenPurpose(row.Purpose), ExpiresAt: row.ExpiresAt}, true, nil
}

// revokeUserSessions revokes every live session of the user and returns
// their IDs.
func revokeUserSessions(ctx context.Context, q *sqlcdb.Queries, userID string) ([]string, error) {
	return q.RevokeUserSessions(ctx, userID)
}

// revokeOtherSessions revokes the user's live sessions except the one with
// ID except and returns their IDs.
func revokeOtherSessions(ctx context.Context, q *sqlcdb.Queries, userID, except string) ([]string, error) {
	return q.RevokeOtherSessions(ctx, sqlcdb.RevokeOtherSessionsParams{UserID: userID, ExceptID: except})
}
