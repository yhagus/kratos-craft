package data

import (
	"database/sql"

	"gorm.io/gorm"
	"gorm.io/gorm/logger"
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
