package main

import (
	"fmt"
	"os"
	"path/filepath"

	"example.com/starter/internal/migration"
)

const migrationsDir = "migrations"

// placeholder stands for the SQL still to be written in a new migration. It
// parses on every database, so sqlc accepts the file, and fails when run,
// so goose cannot record it whichever tool applies it.
const placeholder = "SELECT migration_not_implemented();"

const sqlTemplate = `-- +goose Up
-- Replace the next line with the SQL that makes the change. Until then,
-- make db-migrate applies no pending migration.
` + placeholder + `

-- +goose Down
-- Replace the next line with the SQL that undoes the change. Until then,
-- make db-rollback leaves this migration applied.
` + placeholder + `
`

// create writes the next migration without reading the configuration or
// connecting to a database.
func create(name string) error {
	return migration.Create(migrationsDir, name, func(id string) error {
		path := filepath.Join(migrationsDir, id+".sql")
		if err := migration.WriteFile(path, []byte(sqlTemplate)); err != nil {
			return err
		}
		fmt.Println("Created", path)
		fmt.Println("Write its Up and Down sections, then run make db-migrate to apply it.")
		if _, err := os.Stat("sqlc.yaml"); err == nil {
			fmt.Println("After editing the SQL, run make sqlc to regenerate the query bindings.")
		}
		return nil
	})
}
