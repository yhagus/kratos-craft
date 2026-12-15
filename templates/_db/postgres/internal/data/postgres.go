package data

import (
	"database/sql"
	"errors"
	"net/url"

	_ "github.com/jackc/pgx/v5/stdlib"

	"example.com/starter/internal/conf"
)

func Open(cfg *conf.Config) (*sql.DB, error) {
	dsn := url.URL{
		Scheme:   "postgres",
		Host:     cfg.DbAddr,
		User:     url.UserPassword(cfg.DbUser, cfg.DbPassword),
		Path:     "/" + cfg.DbName,
		RawQuery: url.Values{"sslmode": {cfg.DbSslmode}}.Encode(),
	}
	db, err := sql.Open("pgx", dsn.String())
	if err != nil {
		return nil, errors.New("invalid database configuration")
	}
	return db, nil
}
