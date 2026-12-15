package data

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"example.com/starter/internal/biz"
)

// WithAccountTransaction runs fn in a transaction covering the account, its
// single-use tokens and its mail.
func (s *Store) WithAccountTransaction(ctx context.Context, fn func(biz.AccountWriter) error) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return fn(accountWriter{outboxWriter{tx}, tokenWriter{tx}, tx})
	})
}

type accountWriter struct {
	outboxWriter
	tokenWriter
	tx *gorm.DB
}

func (w accountWriter) InsertUser(ctx context.Context, u biz.User, role string) error {
	tx := w.tx.WithContext(ctx)
	row := user{ID: u.ID, Name: u.Name, Email: u.Email, PasswordDigest: u.PasswordDigest, EmailVerified: u.EmailVerified}
	if err := tx.Create(&row).Error; err != nil {
		return userError(err)
	}
	result := tx.Exec("INSERT INTO user_roles(user_id,role_id) SELECT ?,id FROM roles WHERE name = ? FOR KEY SHARE", u.ID, role)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return fmt.Errorf("role %q is missing: run make db-seed", role)
	}
	return nil
}

func (w accountWriter) LockUserByEmail(ctx context.Context, email string) (biz.User, bool, error) {
	var row user
	result := w.tx.WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("email = ?", email).Limit(1).Find(&row)
	return row.entity(), result.RowsAffected == 1, result.Error
}

func (w accountWriter) LockUser(ctx context.Context, id string) (biz.User, bool, error) {
	var row user
	result := w.tx.WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("id = ?", id).Limit(1).Find(&row)
	return row.entity(), result.RowsAffected == 1, result.Error
}

func (w accountWriter) SetPasswordDigest(ctx context.Context, userID, digest string) error {
	return w.tx.WithContext(ctx).Model(&user{}).Where("id = ?", userID).
		Updates(map[string]any{"password_digest": digest, "updated_at": time.Now().UTC()}).Error
}

func (w accountWriter) RevokeSessions(ctx context.Context, userID, except string) ([]string, error) {
	if except == "" {
		return revokeAll(w.tx.WithContext(ctx), userID)
	}
	var ids []string
	err := w.tx.WithContext(ctx).Raw(`UPDATE sessions SET revoked_at=now(), refresh_digest=NULL
 WHERE user_id=? AND id<>? AND revoked_at IS NULL RETURNING id`, userID, except).Scan(&ids).Error
	return ids, err
}

func (w accountWriter) MarkEmailVerified(ctx context.Context, userID string) error {
	return w.tx.WithContext(ctx).Model(&user{}).Where("id = ?", userID).
		Updates(map[string]any{"email_verified": true, "updated_at": time.Now().UTC()}).Error
}

func (w accountWriter) Profile(ctx context.Context, userID string) (biz.Profile, error) {
	return (&Store{w.tx}).Profile(ctx, userID)
}
