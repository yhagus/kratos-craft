package data

import (
	"context"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"example.com/starter/internal/biz"
)

type session struct {
	ID, UserID                       string
	UserAgent, IP                    *string
	CreatedAt, LastUsedAt, ExpiresAt time.Time
	RevokedAt                        *time.Time
	RefreshDigest                    []byte
}

func sessionRow(s biz.Session) session {
	return session{ID: s.ID, UserID: s.UserID, UserAgent: s.UserAgent, IP: s.IP,
		CreatedAt: s.CreatedAt, LastUsedAt: s.LastUsedAt, ExpiresAt: s.ExpiresAt,
		RevokedAt: s.RevokedAt, RefreshDigest: s.RefreshDigest}
}

func (row session) entity() biz.Session {
	return biz.Session{ID: row.ID, UserID: row.UserID, UserAgent: row.UserAgent, IP: row.IP,
		CreatedAt: row.CreatedAt, LastUsedAt: row.LastUsedAt, ExpiresAt: row.ExpiresAt,
		RevokedAt: row.RevokedAt, RefreshDigest: row.RefreshDigest}
}

func (row user) entity() biz.User {
	return biz.User{ID: row.ID, Name: row.Name, Email: row.Email, EmailVerified: row.EmailVerified,
		PasswordDigest: row.PasswordDigest, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt}
}

func (s *Store) Credentials(ctx context.Context, email string) (biz.User, error) {
	var u user
	err := s.db.WithContext(ctx).Table("users").Where("email = ?", email).Limit(1).Find(&u).Error
	return u.entity(), err
}

func (s *Store) Profile(ctx context.Context, id string) (biz.Profile, error) {
	db := s.db.WithContext(ctx)
	var u user
	if err := db.Omit("password_digest").Where("id = ?", id).Take(&u).Error; err != nil {
		return biz.Profile{}, userError(err)
	}
	profiles, err := loadProfiles(db, []user{u})
	if err != nil {
		return biz.Profile{}, err
	}
	return profiles[0], nil
}

// Recheck credentials after Argon2id, serializing insertion with password changes and deletion.
func (s *Store) CreateSession(ctx context.Context, session biz.Session, expected biz.User) (bool, error) {
	var created bool
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var current user
		result := tx.Clauses(clause.Locking{Strength: "SHARE"}).Where("id = ?", session.UserID).Limit(1).Find(&current)
		if result.Error != nil {
			return result.Error
		}
		// Verifying the email meanwhile cannot invalidate the checked credentials.
		unverified := expected.EmailVerified && !current.EmailVerified
		if result.RowsAffected == 0 || current.PasswordDigest != expected.PasswordDigest || current.Email != expected.Email || unverified {
			return nil
		}
		row := sessionRow(session)
		created = true
		return tx.Create(&row).Error
	})
	return created, err
}

func (s *Store) ActiveSession(ctx context.Context, userID, sid string) (bool, error) {
	var count int64
	err := s.db.WithContext(ctx).Model(&session{}).Where("id = ? AND user_id = ? AND revoked_at IS NULL AND expires_at > CURRENT_TIMESTAMP(6)", sid, userID).Count(&count).Error
	return count == 1, err
}

func (s *Store) RevokeSession(ctx context.Context, userID, sid string) (bool, error) {
	result := s.db.WithContext(ctx).Model(&session{}).Where("id = ? AND user_id = ? AND revoked_at IS NULL", sid, userID).Updates(map[string]any{"revoked_at": time.Now().UTC(), "refresh_digest": nil})
	return result.RowsAffected == 1, result.Error
}

func (s *Store) RotateRefresh(ctx context.Context, digest []byte, rotate func(*biz.Session) error) (string, error) {
	var revoked string
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var row session
		// Under READ COMMITTED a duplicate waits for the winner, then sees
		// its committed history in the next statement. Commit reuse revocation
		// before reporting the authentication failure.
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("refresh_digest = ?", digest).Limit(1).Find(&row).Error; err != nil {
			return err
		}
		if row.ID == "" {
			ids, err := revokeSessions(tx, "id IN (SELECT session_id FROM spent_refresh_tokens WHERE digest = ?)", digest)
			if len(ids) > 0 {
				revoked = ids[0]
			}
			return err
		}
		updated := row.entity()
		if err := rotate(&updated); err != nil {
			return err
		}
		if err := tx.Exec("INSERT INTO spent_refresh_tokens(session_id,digest) VALUES (?,?)", row.ID, digest).Error; err != nil {
			return err
		}
		return tx.Model(&row).Select("RefreshDigest", "LastUsedAt", "ExpiresAt").Updates(sessionRow(updated)).Error
	})
	return revoked, err
}

func (s *Store) Sessions(ctx context.Context, userID string) ([]biz.Session, error) {
	var rows []session
	err := s.db.WithContext(ctx).Omit("refresh_digest").Where("user_id = ? AND revoked_at IS NULL AND expires_at > CURRENT_TIMESTAMP(6)", userID).Order("created_at DESC, id DESC").Find(&rows).Error
	sessions := make([]biz.Session, len(rows))
	for i, row := range rows {
		sessions[i] = row.entity()
	}
	return sessions, err
}

func (s *Store) RevokeOtherSessions(ctx context.Context, userID, except string) ([]string, error) {
	var ids []string
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var err error
		ids, err = revokeSessions(tx, "user_id = ? AND id <> ?", userID, except)
		return err
	})
	return ids, err
}

// revokeSessions revokes the live sessions matching where and returns their
// IDs. Call it inside a transaction: the rows stay locked until it ends.
func revokeSessions(tx *gorm.DB, where string, args ...any) ([]string, error) {
	var ids []string
	err := tx.Model(&session{}).Clauses(clause.Locking{Strength: "UPDATE"}).
		Where(where, args...).Where("revoked_at IS NULL").Pluck("id", &ids).Error
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	err = tx.Model(&session{}).Where("id IN ?", ids).
		Updates(map[string]any{"revoked_at": gorm.Expr("CURRENT_TIMESTAMP(6)"), "refresh_digest": nil}).Error
	return ids, err
}
