package migrations

import (
	"embed"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
)

// A new migration's functions return these placeholders until the developer
// implements them.
var (
	errUpNotImplemented   = errors.New("up is not implemented")
	errDownNotImplemented = errors.New("down is not implemented")
)

// placeholder names the variable a migration's source mentions while one of
// its functions is unfinished.
type placeholder string

const (
	upPlaceholder   placeholder = "errUpNotImplemented"
	downPlaceholder placeholder = "errDownNotImplemented"
)

// sources holds this package's files, so a compiled command can tell which
// migrations are unfinished without running them.
//
//go:embed *.go
var sources embed.FS

// UnfinishedError reports a migration with a placeholder left in one of its
// functions.
type UnfinishedError struct {
	name    string
	missing placeholder
}

func (e *UnfinishedError) Error() string {
	if e.missing == downPlaceholder {
		return fmt.Sprintf("migrations/%s.go: the down function is not implemented: replace %s with the code that undoes the change, then run the rollback again. The migration stays applied", e.name, e.missing)
	}
	return fmt.Sprintf("migrations/%s.go: the up function is not implemented: replace %s with the code that makes the change, then migrate again. The migration stays pending", e.name, e.missing)
}

// checkFinished returns an *UnfinishedError when the source file of the
// migration called name uses p outside comments. It cannot check a
// migration written in a file with another name.
func checkFinished(name string, p placeholder) error {
	source, err := sources.ReadFile(name + ".go")
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	file, err := parser.ParseFile(token.NewFileSet(), name+".go", source, parser.SkipObjectResolution)
	if err != nil {
		return err
	}
	for node := range ast.Preorder(file) {
		if ident, ok := node.(*ast.Ident); ok && ident.Name == string(p) {
			return &UnfinishedError{name, p}
		}
	}
	return nil
}
