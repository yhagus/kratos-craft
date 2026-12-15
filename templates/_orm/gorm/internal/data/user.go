package data

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"example.com/starter/internal/biz"
)

type userRepo struct{ *Store }

func NewUserRepo(s *Store) biz.UserRepo { return userRepo{s} }

func (r userRepo) List(ctx context.Context, search string, offset, limit int) ([]biz.Profile, int64, error) {
	db := r.db.WithContext(ctx).Model(&user{})
	if search != "" {
		db = db.Where("strpos(lower(email),lower(?)) > 0 OR strpos(lower(name),lower(?)) > 0", search, search)
	}
	var count int64
	if err := db.Count(&count).Error; err != nil {
		return nil, 0, err
	}
	var users []user
	if err := db.Omit("password_digest").Order("email").Limit(limit).Offset(offset).Find(&users).Error; err != nil {
		return nil, 0, err
	}
	profiles, err := loadProfiles(r.db.WithContext(ctx), users)
	return profiles, count, err
}

func loadProfiles(db *gorm.DB, users []user) ([]biz.Profile, error) {
	profiles := make([]biz.Profile, len(users))
	if len(users) == 0 {
		return profiles, nil
	}
	ids := make([]string, len(users))
	index := make(map[string]int, len(users))
	for i, u := range users {
		profiles[i].User = u.entity()
		ids[i] = u.ID
		index[u.ID] = i
	}
	var roles []struct{ UserID, ID, Name string }
	if err := db.Table("user_roles").Select("user_id, roles.id, roles.name").Joins("JOIN roles ON roles.id=user_roles.role_id").Where("user_id IN ?", ids).Order("roles.name").Find(&roles).Error; err != nil {
		return nil, err
	}
	for _, r := range roles {
		p := &profiles[index[r.UserID]]
		p.Roles = append(p.Roles, biz.Role{ID: r.ID, Name: r.Name})
	}
	var grants []struct{ UserID, Permission string }
	if err := db.Table("user_roles").Distinct("user_id", "permission").Joins("JOIN role_permissions USING (role_id)").Where("user_id IN ?", ids).Order("permission").Find(&grants).Error; err != nil {
		return nil, err
	}
	for _, g := range grants {
		p := &profiles[index[g.UserID]]
		p.Permissions = append(p.Permissions, g.Permission)
	}
	return profiles, nil
}

func userError(err error) error {
	var sqlErr interface{ SQLState() string }
	if errors.As(err, &sqlErr) && sqlErr.SQLState() == "23505" {
		return biz.Failure("USER_EMAIL_TAKEN")
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return biz.Failure("NOT_FOUND")
	}
	return err
}

func replaceRoles(tx *gorm.DB, id string, roles []string) error {
	if err := tx.Where("user_id = ?", id).Delete(&userRole{}).Error; err != nil {
		return err
	}
	if len(roles) == 0 {
		return nil
	}
	result := tx.Exec("INSERT INTO user_roles(user_id,role_id) SELECT ?,id FROM roles WHERE id IN ? FOR KEY SHARE", id, roles)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != int64(len(roles)) {
		return biz.UnknownRole
	}
	return nil
}

func (r userRepo) Create(ctx context.Context, u biz.User, roles []string) (biz.Profile, error) {
	var profile biz.Profile
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		row := user{ID: u.ID, Name: u.Name, Email: u.Email, PasswordDigest: u.PasswordDigest, EmailVerified: u.EmailVerified}
		if err := tx.Create(&row).Error; err != nil {
			return userError(err)
		}
		if err := replaceRoles(tx, u.ID, roles); err != nil {
			return err
		}
		var err error
		profile, err = (&Store{tx}).Profile(ctx, u.ID)
		return err
	})
	return profile, err
}

func revokeAll(tx *gorm.DB, id string) ([]string, error) {
	var ids []string
	err := tx.Raw("UPDATE sessions SET revoked_at=now(),refresh_digest=NULL WHERE user_id=? AND revoked_at IS NULL RETURNING id", id).Scan(&ids).Error
	return ids, err
}

func (r userRepo) Update(ctx context.Context, id string, p biz.UserPatch) (biz.Profile, []string, error) {
	var profile biz.Profile
	var revoked []string
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		changes := map[string]any{"updated_at": time.Now().UTC()}
		if p.Email != nil {
			changes["email"] = *p.Email
		}
		if p.Name != nil {
			changes["name"] = *p.Name
		}
		if p.EmailVerified != nil {
			changes["email_verified"] = *p.EmailVerified
		}
		if p.PasswordDigest != "" {
			changes["password_digest"] = p.PasswordDigest
		}
		result := tx.Model(&user{}).Where("id = ?", id).Updates(changes)
		if result.Error != nil {
			return userError(result.Error)
		}
		if result.RowsAffected == 0 {
			return biz.Failure("NOT_FOUND")
		}
		if p.RoleIDs != nil {
			if err := replaceRoles(tx, id, *p.RoleIDs); err != nil {
				return err
			}
		}
		var err error
		if p.PasswordDigest != "" {
			revoked, err = revokeAll(tx, id)
			if err != nil {
				return err
			}
		}
		profile, err = (&Store{tx}).Profile(ctx, id)
		return err
	})
	return profile, revoked, err
}

func (r userRepo) Delete(ctx context.Context, id string) ([]string, error) {
	var ids []string
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var row user
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").Where("id = ?", id).Take(&row).Error; err != nil {
			return userError(err)
		}
		var err error
		ids, err = revokeAll(tx, id)
		if err != nil {
			return err
		}
		return tx.Delete(&row).Error
	})
	return ids, err
}
