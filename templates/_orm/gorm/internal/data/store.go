package data

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"

	"example.com/starter/internal/biz"
)

// Store keeps business data in the relational database. Its SQL runs on
// PostgreSQL and MySQL alike; dialect.go holds what differs.
type Store struct{ db *gorm.DB }

func NewStore(pool *sql.DB) (*Store, error) {
	db, err := gorm.Open(dialect(pool), &gorm.Config{
		DisableAutomaticPing: true,
		// Report unique violations as gorm.ErrDuplicatedKey on every database.
		TranslateError: true,
		Logger:         logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		return nil, err
	}
	return &Store{db: db}, nil
}

func (s *Store) WithRoleTransaction(ctx context.Context, fn func(biz.RoleWriter) error) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return fn(roleWriter{tx})
	})
}

type roleWriter struct{ tx *gorm.DB }

type role struct {
	CreatedAt, UpdatedAt time.Time
	ID                   string
	Name                 string
	Description          string
	IsSystem             bool
}

type rolePermission struct {
	RoleID     string
	Permission string
}

func (w roleWriter) InsertRole(ctx context.Context, r biz.Role) error {
	return roleWriteError(w.tx.WithContext(ctx).Create(&role{ID: r.ID, Name: r.Name, Description: r.Description, IsSystem: r.IsSystem}).Error)
}

func (w roleWriter) Grant(ctx context.Context, id string, permissions []string) error {
	if len(permissions) == 0 {
		return nil
	}
	grants := make([]rolePermission, len(permissions))
	for i, p := range permissions {
		grants[i] = rolePermission{RoleID: id, Permission: p}
	}
	return w.tx.WithContext(ctx).Create(&grants).Error
}

func (s *Store) Roles(ctx context.Context, id string) ([]biz.Role, error) {
	return readRoles(s.db.WithContext(ctx), id)
}

func readRoles(db *gorm.DB, id string) ([]biz.Role, error) {
	q := db.Table("roles").Select("roles.*, role_permissions.permission").Joins("LEFT JOIN role_permissions ON roles.id = role_permissions.role_id").Order("roles.name, role_permissions.permission")
	if id != "" {
		q = q.Where("roles.id = ?", id)
	}
	var rows []struct {
		ID, Name, Description string
		IsSystem              bool
		CreatedAt, UpdatedAt  time.Time
		Permission            *string
	}
	if err := q.Scan(&rows).Error; err != nil {
		return nil, err
	}
	var roles []biz.Role
	for _, row := range rows {
		if len(roles) == 0 || roles[len(roles)-1].ID != row.ID {
			roles = append(roles, biz.Role{ID: row.ID, Name: row.Name, Description: row.Description, IsSystem: row.IsSystem, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt})
		}
		if row.Permission != nil {
			r := &roles[len(roles)-1]
			r.Permissions = append(r.Permissions, *row.Permission)
		}
	}
	if id != "" && len(roles) == 0 {
		return nil, biz.Failure("NOT_FOUND")
	}
	return roles, nil
}

func roleWriteError(err error) error {
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return biz.Failure("ROLE_NAME_TAKEN")
	}
	return err
}

func (w roleWriter) LockedRole(id string) (biz.Role, error) {
	var row role
	err := w.tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", id).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return biz.Role{}, biz.Failure("NOT_FOUND")
	}
	if err != nil {
		return biz.Role{}, err
	}
	var grants []string
	err = w.tx.Model(&rolePermission{}).Where("role_id = ?", id).Order("permission").Pluck("permission", &grants).Error
	return biz.Role{ID: row.ID, Name: row.Name, Description: row.Description, IsSystem: row.IsSystem, Permissions: grants, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt}, err
}

func (w roleWriter) UpdateRole(r biz.Role) error {
	return roleWriteError(w.tx.Model(&role{}).Where("id = ?", r.ID).Updates(map[string]any{"name": r.Name, "description": r.Description}).Error)
}

func (w roleWriter) DeleteRole(id string) error {
	return w.tx.Where("id = ?", id).Delete(&role{}).Error
}
