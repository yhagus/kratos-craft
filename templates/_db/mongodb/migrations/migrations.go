// Package migrations versions the database layout. Each migration is a pair
// of Go functions in a file named after it, listed in registry.go; the
// schema_migrations collection records which ones ran.
package migrations

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

// Migration changes the layout one step forward, and back.
type Migration struct {
	// Name identifies the migration as its file does, such as 00001_roles.
	Name     string
	Up, Down func(ctx context.Context, db *mongo.Database) error
}

// historyCollection records applied migrations by name.
const historyCollection = "schema_migrations"

type record struct {
	Name      string    `bson:"_id"`
	AppliedAt time.Time `bson:"appliedAt"`
}

// ErrNothingApplied reports a rollback with no applied migration.
var ErrNothingApplied = errors.New("no applied migration to roll back")

// Status is whether one migration has run.
type Status struct {
	Name    string
	Applied bool
}

// History lists every migration in order with whether it has run.
func History(ctx context.Context, db *mongo.Database) ([]Status, error) {
	applied, err := appliedNames(ctx, db)
	if err != nil {
		return nil, err
	}
	history := make([]Status, len(all))
	for i, m := range all {
		history[i] = Status{Name: m.Name, Applied: slices.Contains(applied, m.Name)}
	}
	return history, nil
}

// Up applies the pending migrations in order. Run it from one process at a
// time. A migration that fails can be rerun: each step tolerates its own
// partial application. While a pending migration is unfinished, Up applies
// none and returns an *UnfinishedError.
func Up(ctx context.Context, db *mongo.Database) error {
	history, err := History(ctx, db)
	if err != nil {
		return err
	}
	for i, status := range history {
		if status.Applied {
			continue
		}
		if err := checkFinished(all[i], upPlaceholder); err != nil {
			return fmt.Errorf("no migration was applied: %w", err)
		}
	}
	for i, status := range history {
		if status.Applied {
			continue
		}
		m := all[i]
		err := m.Up(ctx, db)
		if errors.Is(err, errUpNotImplemented) {
			err = &UnfinishedError{name: m.Name, missing: upPlaceholder}
		}
		if err != nil {
			return fmt.Errorf("apply %s: %w", m.Name, err)
		}
		if _, err := db.Collection(historyCollection).InsertOne(ctx, record{Name: m.Name, AppliedAt: time.Now().UTC()}); err != nil {
			return fmt.Errorf("record %s: %w", m.Name, err)
		}
	}
	return nil
}

// Down undoes the newest applied migration. It returns ErrNothingApplied
// when none has run and an *UnfinishedError when the migration cannot be
// undone yet.
func Down(ctx context.Context, db *mongo.Database) error {
	history, err := History(ctx, db)
	if err != nil {
		return err
	}
	for i := len(history) - 1; i >= 0; i-- {
		if !history[i].Applied {
			continue
		}
		m := all[i]
		if err := checkFinished(m, downPlaceholder); err != nil {
			return fmt.Errorf("nothing was rolled back: %w", err)
		}
		err := m.Down(ctx, db)
		if errors.Is(err, errDownNotImplemented) {
			err = &UnfinishedError{name: m.Name, missing: downPlaceholder}
		}
		if err != nil {
			return fmt.Errorf("undo %s: %w", m.Name, err)
		}
		if _, err := db.Collection(historyCollection).DeleteOne(ctx, bson.D{{Key: "_id", Value: m.Name}}); err != nil {
			return fmt.Errorf("unrecord %s: %w", m.Name, err)
		}
		return nil
	}
	return ErrNothingApplied
}

func appliedNames(ctx context.Context, db *mongo.Database) ([]string, error) {
	cursor, err := db.Collection(historyCollection).Find(ctx, bson.D{})
	if err != nil {
		return nil, err
	}
	var records []record
	if err := cursor.All(ctx, &records); err != nil {
		return nil, err
	}
	names := make([]string, len(records))
	for i, r := range records {
		names[i] = r.Name
	}
	return names, nil
}

// namespaceExists is the server's error code for creating a collection that
// exists.
const namespaceExists = 48

// createCollection creates the named collection, unless a partial earlier
// run did, and its indexes.
func createCollection(ctx context.Context, db *mongo.Database, name string, indexes ...mongo.IndexModel) error {
	err := db.CreateCollection(ctx, name)
	var server mongo.ServerError
	if errors.As(err, &server) && server.HasErrorCode(namespaceExists) {
		err = nil
	}
	if err != nil || len(indexes) == 0 {
		return err
	}
	_, err = db.Collection(name).Indexes().CreateMany(ctx, indexes)
	return err
}

// drop returns a migration step that drops the named collection with its
// documents and indexes.
func drop(name string) func(context.Context, *mongo.Database) error {
	return func(ctx context.Context, db *mongo.Database) error {
		return db.Collection(name).Drop(ctx)
	}
}
