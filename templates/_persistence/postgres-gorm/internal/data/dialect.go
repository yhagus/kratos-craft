package data

import (
	"database/sql"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// dialect lets GORM write PostgreSQL through pool.
func dialect(pool *sql.DB) gorm.Dialector {
	return postgres.New(postgres.Config{Conn: pool})
}
