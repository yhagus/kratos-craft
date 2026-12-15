package data

import (
	"context"
	"time"

	"example.com/starter/internal/biz"
)

func (s *Store) Credentials(ctx context.Context, email string) (biz.User, error) {
	var u biz.User
	err := s.db.WithContext(ctx).Table("users").Where("email = ?", email).Limit(1).Find(&u).Error
	return u, err
}

func (s *Store) Profile(ctx context.Context, id string) (biz.Profile, error) {
	db := s.db.WithContext(ctx)
	var p biz.Profile
	if err := db.Table("users").Omit("password_digest").Where("id = ?", id).Take(&p.User).Error; err != nil {
		return p, err
	}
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
	return s.db.WithContext(ctx).Create(&session).Error
}

func (s *Store) ActiveSession(ctx context.Context, userID, sid string) (bool, error) {
	var count int64
	err := s.db.WithContext(ctx).Model(&biz.Session{}).Where("id = ? AND user_id = ? AND revoked_at IS NULL AND expires_at > now()", sid, userID).Count(&count).Error
	return count == 1, err
}

func (s *Store) RevokeSession(ctx context.Context, userID, sid string) error {
	return s.db.WithContext(ctx).Model(&biz.Session{}).Where("id = ? AND user_id = ? AND revoked_at IS NULL", sid, userID).Updates(map[string]any{"revoked_at": time.Now().UTC(), "refresh_digest": nil}).Error
}
