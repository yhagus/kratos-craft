package data

import (
	"context"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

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

func (w tokenWriter) FindToken(ctx context.Context, purpose biz.TokenPurpose, digest []byte) (biz.OneTimeToken, bool, error) {
	var r verificationToken
	result := w.tx.WithContext(ctx).Where("digest = ? AND purpose = ?", digest, purpose).Limit(1).Find(&r)
	return r.entity(), result.RowsAffected == 1, result.Error
}

func (w tokenWriter) TakeToken(ctx context.Context, purpose biz.TokenPurpose, digest []byte) (biz.OneTimeToken, bool, error) {
	tx := w.tx.WithContext(ctx)
	var r verificationToken
	// The row lock lets only one redeemer win: the others wait, then find it deleted.
	result := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("digest = ? AND purpose = ?", digest, purpose).Limit(1).Find(&r)
	if result.Error != nil || result.RowsAffected == 0 {
		return biz.OneTimeToken{}, false, result.Error
	}
	if err := tx.Where("digest = ?", digest).Delete(&verificationToken{}).Error; err != nil {
		return biz.OneTimeToken{}, false, err
	}
	return r.entity(), true, nil
}

func (r verificationToken) entity() biz.OneTimeToken {
	return biz.OneTimeToken{Digest: r.Digest, UserID: r.UserID, Purpose: r.Purpose, ExpiresAt: r.ExpiresAt}
}

func (s *Store) TokenActive(ctx context.Context, purpose biz.TokenPurpose, digest []byte, now time.Time) (bool, error) {
	var count int64
	err := s.db.WithContext(ctx).Model(&verificationToken{}).
		Where("digest = ? AND purpose = ? AND expires_at > ?", digest, purpose, now).Count(&count).Error
	return count == 1, err
}
