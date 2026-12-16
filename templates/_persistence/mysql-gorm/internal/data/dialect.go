package data

import (
	"database/sql"

	"gorm.io/driver/mysql"
	"gorm.io/gorm"
)

// dialect lets GORM write MySQL 8 through pool. Skipping the version query
// keeps startup independent of the database, like the PostgreSQL dialect.
func dialect(pool *sql.DB) gorm.Dialector {
	return mysql.New(mysql.Config{Conn: pool, SkipInitializeWithVersion: true})
}
