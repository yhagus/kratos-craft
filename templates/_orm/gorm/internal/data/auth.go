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
	var p biz.Profile
	var u user
	if err := db.Table("users").Omit("password_digest").Where("id = ?", id).Take(&u).Error; err != nil {
		return p, err
	}
	p.User = u.entity()
	var roles []role
	if err := db.Table("roles").Select("roles.id,roles.name").Joins("JOIN user_roles ON roles.id = user_roles.role_id").Where("user_roles.user_id = ?", id).Order("roles.name").Find(&roles).Error; err != nil {
		return p, err
	}
	for _, r := range roles {
		p.Roles = append(p.Roles, biz.Role{ID: r.ID, Name: r.Name})
	}
	err := db.Table("role_permissions").Joins("JOIN user_roles USING (role_id)").Where("user_roles.user_id = ?", id).Distinct().Order("permission").Pluck("permission", &p.Permissions).Error
	return p, err
}

func (s *Store) CreateSession(ctx context.Context, session biz.Session) error {
	row := sessionRow(session)
	return s.db.WithContext(ctx).Create(&row).Error
}

func (s *Store) ActiveSession(ctx context.Context, userID, sid string) (bool, error) {
	var count int64
	err := s.db.WithContext(ctx).Model(&session{}).Where("id = ? AND user_id = ? AND revoked_at IS NULL AND expires_at > now()", sid, userID).Count(&count).Error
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
			return tx.Raw(`UPDATE sessions SET revoked_at = now(), refresh_digest = NULL
                WHERE id = (SELECT session_id FROM spent_refresh_tokens WHERE digest = ?)
                AND revoked_at IS NULL RETURNING id`, digest).Scan(&revoked).Error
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
	err := s.db.WithContext(ctx).Omit("refresh_digest").Where("user_id = ? AND revoked_at IS NULL AND expires_at > now()", userID).Order("created_at DESC, id DESC").Find(&rows).Error
	sessions := make([]biz.Session, len(rows))
	for i, row := range rows {
		sessions[i] = row.entity()
	}
	return sessions, err
}

func (s *Store) RevokeOtherSessions(ctx context.Context, userID, except string) ([]string, error) {
	var ids []string
	err := s.db.WithContext(ctx).Raw(`UPDATE sessions SET revoked_at=now(), refresh_digest=NULL
 WHERE user_id=? AND id<>? AND revoked_at IS NULL RETURNING id`, userID, except).Scan(&ids).Error
	return ids, err
}
