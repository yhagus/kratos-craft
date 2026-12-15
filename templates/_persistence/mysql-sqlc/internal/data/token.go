package data

import (
	"context"
	"time"

	"example.com/starter/internal/biz"
	"example.com/starter/internal/data/sqlcdb"
)

// tokenWriter implements biz.TokenWriter inside a transaction. Producers
// embed it in their own transactional writer, next to outboxWriter.
type tokenWriter struct{ q *sqlcdb.Queries }

func (w tokenWriter) ReplaceTokens(ctx context.Context, t biz.OneTimeToken) error {
	err := w.q.DeleteUserTokens(ctx, sqlcdb.DeleteUserTokensParams{UserID: t.UserID, Purpose: string(t.Purpose)})
	if err != nil {
		return err
	}
	return w.q.InsertToken(ctx, sqlcdb.InsertTokenParams{Digest: t.Digest, UserID: t.UserID, Purpose: string(t.Purpose), ExpiresAt: t.ExpiresAt})
}

func (w tokenWriter) FindToken(ctx context.Context, purpose biz.TokenPurpose, digest []byte) (biz.OneTimeToken, bool, error) {
	row, err := w.q.FindToken(ctx, sqlcdb.FindTokenParams{Digest: digest, Purpose: string(purpose)})
	if noRows(err) {
		return biz.OneTimeToken{}, false, nil
	}
	if err != nil {
		return biz.OneTimeToken{}, false, err
	}
	return biz.OneTimeToken{Digest: row.Digest, UserID: row.UserID, Purpose: biz.TokenPurpose(row.Purpose), ExpiresAt: row.ExpiresAt}, true, nil
}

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

func (s *Store) TokenActive(ctx context.Context, purpose biz.TokenPurpose, digest []byte, now time.Time) (bool, error) {
	count, err := s.q.CountActiveToken(ctx, sqlcdb.CountActiveTokenParams{Digest: digest, Purpose: string(purpose), ExpiresAt: now})
	return count == 1, err
}
