package data

import (
	"context"

	"example.com/starter/internal/biz"
	"example.com/starter/internal/data/sqlcdb"
)

// The MySQL forms of the steps whose SQL differs between databases; the
// shared stores in internal/data call them. MySQL lacks DELETE ... RETURNING
// and UPDATE ... RETURNING, so each locks the rows first.

func (w tokenWriter) TakeToken(ctx context.Context, purpose biz.TokenPurpose, digest []byte) (biz.OneTimeToken, bool, error) {
	row, err := w.q.LockToken(ctx, sqlcdb.LockTokenParams{Digest: digest, Purpose: string(purpose)})
	if noRows(err) {
		return biz.OneTimeToken{}, false, nil
	}
	if err != nil {
		return biz.OneTimeToken{}, false, err
	}
	if err := w.q.DeleteToken(ctx, digest); err != nil {
		return biz.OneTimeToken{}, false, err
	}
	return biz.OneTimeToken{Digest: row.Digest, UserID: row.UserID, Purpose: biz.TokenPurpose(row.Purpose), ExpiresAt: row.ExpiresAt}, true, nil
}

// revokeOtherSessions revokes the user's live sessions except the one with
// ID except and returns their IDs. Call it inside a transaction.
func revokeOtherSessions(ctx context.Context, q *sqlcdb.Queries, userID, except string) ([]string, error) {
	ids, err := q.LockOtherSessions(ctx, sqlcdb.LockOtherSessionsParams{UserID: userID, ExceptID: except})
	return revokeLocked(ctx, q, ids, err)
}
