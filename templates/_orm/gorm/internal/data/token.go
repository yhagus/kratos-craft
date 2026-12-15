package data

import (
	"context"
	"time"

	"gorm.io/gorm"

	"example.com/starter/internal/biz"
)

type verificationToken struct {
	Digest    []byte
	UserID    string
	Purpose   biz.TokenPurpose
	ExpiresAt time.Time
	CreatedAt time.Time
}

// tokenWriter implements biz.TokenWriter inside a transaction. Producers
// embed it in their own transactional writer, next to outboxWriter.
type tokenWriter struct{ tx *gorm.DB }

func (w tokenWriter) ReplaceTokens(ctx context.Context, t biz.OneTimeToken) error {
	tx := w.tx.WithContext(ctx)
	if err := tx.Where("user_id = ? AND purpose = ?", t.UserID, t.Purpose).Delete(&verificationToken{}).Error; err != nil {
		return err
	}
	return tx.Create(&verificationToken{Digest: t.Digest, UserID: t.UserID, Purpose: t.Purpose,
		ExpiresAt: t.ExpiresAt, CreatedAt: time.Now().UTC()}).Error
}

func (w tokenWriter) TakeToken(ctx context.Context, purpose biz.TokenPurpose, digest []byte) (biz.OneTimeToken, bool, error) {
	var rows []verificationToken
	// Deleting and returning in one statement lets only one redeemer win.
	err := w.tx.WithContext(ctx).Raw(`DELETE FROM verification_tokens WHERE digest = ? AND purpose = ?
		RETURNING digest, user_id, purpose, expires_at`, digest, purpose).Scan(&rows).Error
	if err != nil || len(rows) == 0 {
		return biz.OneTimeToken{}, false, err
	}
	r := rows[0]
	return biz.OneTimeToken{Digest: r.Digest, UserID: r.UserID, Purpose: r.Purpose, ExpiresAt: r.ExpiresAt}, true, nil
}

func (s *Store) TokenActive(ctx context.Context, purpose biz.TokenPurpose, digest []byte, now time.Time) (bool, error) {
	var count int64
	err := s.db.WithContext(ctx).Model(&verificationToken{}).
		Where("digest = ? AND purpose = ? AND expires_at > ?", digest, purpose, now).Count(&count).Error
	return count == 1, err
}
