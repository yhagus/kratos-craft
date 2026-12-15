package data

import (
	"context"
	"database/sql"
	"errors"

	"github.com/go-sql-driver/mysql"

	"example.com/starter/internal/biz"
	"example.com/starter/internal/data/sqlcdb"
)

// Store implements the biz persistence ports with the sqlc queries in
// internal/data/queries. Its methods are safe for concurrent use.
type Store struct {
	db *sql.DB
	q  *sqlcdb.Queries
}

// NewStore wraps an open pool. It never returns an error; the signature
// matches the other data access options.
func NewStore(pool *sql.DB) (*Store, error) {
	return &Store{db: pool, q: sqlcdb.New(pool)}, nil
}

// inTx runs fn in a transaction, READ COMMITTED like every connection Open
// makes, that commits when fn returns nil and rolls back otherwise.
func (s *Store) inTx(ctx context.Context, fn func(q *sqlcdb.Queries) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // a no-op after Commit
	if err := fn(s.q.WithTx(tx)); err != nil {
		return err
	}
	return tx.Commit()
}

// optional maps an empty string to NULL.
func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// erDupEntry is MySQL's error number for a duplicate key.
const erDupEntry = 1062

// uniqueViolation reports whether err is a MySQL duplicate key error.
func uniqueViolation(err error) bool {
	sqlErr, ok := errors.AsType[*mysql.MySQLError](err)
	return ok && sqlErr.Number == erDupEntry
}

// notFound maps a missing row to biz.Failure("NOT_FOUND").
func notFound(err error) error {
	if noRows(err) {
		return biz.Failure("NOT_FOUND")
	}
	return err
}

// noRows reports a query that matched nothing.
func noRows(err error) bool { return errors.Is(err, sql.ErrNoRows) }
