package main

import (
	"errors"
	"fmt"
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"io"
	"os"
	"path/filepath"
	"strings"

	"example.com/starter/internal/migration"
)

const migrationsDir = "migrations"

// goTemplate takes the names of the up and down functions. The migrations
// package declares the placeholders they return.
const goTemplate = `package migrations

import (
	"context"

	"go.mongodb.org/mongo-driver/v2/mongo"
)

// %[1]s makes the change. Until its placeholder is replaced,
// make db-migrate applies no pending migration.
func %[1]s(ctx context.Context, db *mongo.Database) error {
	return errUpNotImplemented
}

// %[2]s undoes the change. Until its placeholder is replaced,
// make db-rollback leaves this migration applied.
func %[2]s(ctx context.Context, db *mongo.Database) error {
	return errDownNotImplemented
}
`

// create writes and registers the next migration without reading the
// configuration or connecting to a database.
func create(name string) error {
	return migration.Create(migrationsDir, name, func(id string) error {
		path := filepath.Join(migrationsDir, id+".go")
		if ignoredByGo(id + ".go") {
			return fmt.Errorf("invalid migration name %q: Go ignores %s.go because of its ending, which marks a test, an operating system or an architecture", name, id)
		}
		up, down := functionNames(name)
		if err := checkUnused(up, down); err != nil {
			return err
		}
		registry := filepath.Join(migrationsDir, "registry.go")
		registered, err := register(registry, id, up, down)
		if err != nil {
			return err
		}
		// The registry comes last: it does not compile without the functions,
		// while they compile without it.
		if err := migration.WriteFile(path, fmt.Appendf(nil, goTemplate, up, down)); err != nil {
			return err
		}
		if err := replaceFile(registry, registered); err != nil {
			return errors.Join(err, os.Remove(path))
		}
		fmt.Println("Created", path, "and registered it in", registry)
		fmt.Println("Implement its up and down functions, then run make db-migrate to apply it.")
		return nil
	})
}

// ignoredByGo reports whether Go leaves file out of a package on some
// platforms because of its name, such as 00008_add_linux.go or
// 00008_add_test.go.
func ignoredByGo(file string) bool {
	if strings.HasSuffix(file, "_test.go") {
		return true
	}
	// No platform is called none, so any platform suffix excludes the file.
	platform := build.Context{GOOS: "none", GOARCH: "none", OpenFile: func(string) (io.ReadCloser, error) {
		return io.NopCloser(strings.NewReader("package migrations")), nil
	}}
	included, err := platform.MatchFile(migrationsDir, file)
	return err != nil || !included
}

// functionNames returns the names of the functions of the migration called
// name: upAddPhone and downAddPhone for add_phone.
func functionNames(name string) (up, down string) {
	var camel strings.Builder
	for word := range strings.SplitSeq(name, "_") {
		camel.WriteString(strings.ToUpper(word[:1]) + word[1:])
	}
	return "up" + camel.String(), "down" + camel.String()
}

// checkUnused returns an error when a file of the migrations package uses
// one of names, which could then not be declared.
func checkUnused(names ...string) error {
	files, err := filepath.Glob(filepath.Join(migrationsDir, "*.go"))
	if err != nil {
		return err
	}
	for _, path := range files {
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		for node := range ast.Preorder(file) {
			ident, ok := node.(*ast.Ident)
			if !ok {
				continue
			}
			for _, name := range names {
				if ident.Name == name {
					return fmt.Errorf("%s already uses the function name %s: choose another migration name", path, name)
				}
			}
		}
	}
	return nil
}
