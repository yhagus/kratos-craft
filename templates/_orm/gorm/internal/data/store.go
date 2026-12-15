package data

import (
	"context"
	"database/sql"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"example.com/starter/internal/biz"
)

type Store struct{ db *gorm.DB }

func NewStore(pool *sql.DB) (*Store, error) {
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: pool}), &gorm.Config{
		DisableAutomaticPing: true,
		Logger:               logger.Default.LogMode(logger.Silent),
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
	ID          string
	Name        string
	Description string
	IsSystem    bool
}

type rolePermission struct {
	RoleID     string
	Permission string
}

func (w roleWriter) InsertRole(ctx context.Context, r biz.Role) error {
	return w.tx.WithContext(ctx).Create(&role{ID: r.ID, Name: r.Name, Description: r.Description, IsSystem: r.IsSystem}).Error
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
