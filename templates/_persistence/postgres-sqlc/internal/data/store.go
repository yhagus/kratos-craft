package data

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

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

// inTx runs fn in a READ COMMITTED transaction that commits when fn returns
// nil and rolls back otherwise.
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

// jsonList encodes values for the queries that take a list as one JSON array.
func jsonList(values []string) json.RawMessage {
	if values == nil {
		values = []string{}
	}
	list, _ := json.Marshal(values) // a []string always encodes
	return list
}

// optional maps an empty string to NULL.
func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// uniqueViolation reports whether err is a PostgreSQL unique constraint
// violation.
func uniqueViolation(err error) bool {
	var sqlErr interface{ SQLState() string }
	return errors.As(err, &sqlErr) && sqlErr.SQLState() == "23505"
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
