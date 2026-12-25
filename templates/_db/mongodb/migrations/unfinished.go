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

// UnfinishedError reports a migration with one function not written yet.
type UnfinishedError struct {
	name string
	// missing is the placeholder of that function.
	missing placeholder
	// unlisted is true when the registry lists no such function, and false when
	// the function still uses its placeholder.
	unlisted bool
}

func (e *UnfinishedError) Error() string {
	function, purpose, action, retry, outcome := "up", "makes the change", "do", "migrate", "The migration stays pending"
	if e.missing == downPlaceholder {
		function, purpose, action, retry, outcome = "down", "undoes the change", "undo", "run the rollback", "The migration stays applied"
	}
	if e.unlisted {
		return fmt.Sprintf("migrations/registry.go lists no %s function for %s: add one that %s, or returns nil when there is nothing to %s, then %s again. %s",
			function, e.name, purpose, action, retry, outcome)
	}
	return fmt.Sprintf("migrations/%s.go: the %s function is not implemented: replace %s with the code that %s, then %s again. %s",
		e.name, function, e.missing, purpose, retry, outcome)
}

// checkFinished returns an *UnfinishedError when m lists no function for the
// direction of p, or when its source file uses p outside comments. It cannot
// check the source of a migration written in a file with another name.
func checkFinished(m Migration, p placeholder) error {
	function := m.Up
	if p == downPlaceholder {
		function = m.Down
	}
	if function == nil {
		return &UnfinishedError{name: m.Name, missing: p, unlisted: true}
	}
	source, err := sources.ReadFile(m.Name + ".go")
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	file, err := parser.ParseFile(token.NewFileSet(), m.Name+".go", source, parser.SkipObjectResolution)
	if err != nil {
		return err
	}
	for node := range ast.Preorder(file) {
		if ident, ok := node.(*ast.Ident); ok && ident.Name == string(p) {
			return &UnfinishedError{name: m.Name, missing: p}
		}
	}
	return nil
}
