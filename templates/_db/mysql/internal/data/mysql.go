package data

import (
	"database/sql"
	"errors"
	"time"

	"github.com/go-sql-driver/mysql"

	"example.com/starter/internal/conf"
)

// tlsModes maps DB_SSLMODE, named after PostgreSQL's sslmode, to the
// driver's tls setting.
var tlsModes = map[string]string{
	"disable":     "false",
	"allow":       "preferred",
	"prefer":      "preferred",
	"require":     "skip-verify",
	"verify-ca":   "true",
	"verify-full": "true",
}

// Open returns a MySQL pool. Every connection works in UTC under READ
// COMMITTED, the isolation the stores are written for, so a statement sees
// rows committed by transactions it waited on.
func Open(cfg *conf.Config) (*sql.DB, error) {
	tls, ok := tlsModes[cfg.DbSslmode]
	if !ok {
		return nil, errors.New("invalid database configuration")
	}
	dsn := mysql.NewConfig()
	dsn.Net = "tcp"
	dsn.Addr = cfg.DbAddr
	dsn.User = cfg.DbUser
	dsn.Passwd = cfg.DbPassword
	dsn.DBName = cfg.DbName
	dsn.TLSConfig = tls
	dsn.ParseTime = true
	dsn.Loc = time.UTC
	dsn.Params = map[string]string{"time_zone": "'+00:00'", "transaction_isolation": "'READ-COMMITTED'"}
	db, err := sql.Open("mysql", dsn.FormatDSN())
	if err != nil {
		return nil, errors.New("invalid database configuration")
	}
	return db, nil
}
