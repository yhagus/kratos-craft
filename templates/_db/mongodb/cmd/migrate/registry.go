package main

import (
	"bytes"
	"errors"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/scanner"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// register returns the source of the registry at path with the migration id
// added to the end of its list. The rest keeps its comments and layout, as
// far as gofmt does. It fails when the list is not one it can extend safely.
func register(path, id, up, down string) ([]byte, error) {
	source, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, source, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	list := migrationList(file)
	if list == nil {
		return nil, fmt.Errorf("%s: want the migrations in one plain list, var all = []Migration{...}", path)
	}
	if err := checkOrder(list, id); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}

	offset := fset.File(file.FileStart).Offset
	last, closing := offset(list.Lbrace)+1, offset(list.Rbrace)
	comma := ""
	if n := len(list.Elts); n > 0 {
		last = offset(list.Elts[n-1].End())
		if !startsWithComma(source[last:closing]) {
			comma = ","
		}
	}
	newline := "\n"
	if bytes.HasSuffix(bytes.TrimRight(source[:closing], " \t"), []byte("\n")) {
		newline = ""
	}
	entry := fmt.Sprintf("{Name: %q, Up: %s, Down: %s},\n", id, up, down)
	return format.Source(fmt.Appendf(nil, "%s%s%s%s%s%s", source[:last], comma, source[last:closing], newline, entry, source[closing:]))
}

// migrationList returns the literal file assigns to the package variable
// all, or nil when it is not a []Migration{...}.
func migrationList(file *ast.File) *ast.CompositeLit {
	for _, decl := range file.Decls {
		vars, ok := decl.(*ast.GenDecl)
		if !ok || vars.Tok != token.VAR {
			continue
		}
		for _, spec := range vars.Specs {
			spec := spec.(*ast.ValueSpec)
			if len(spec.Names) != 1 || spec.Names[0].Name != "all" || len(spec.Values) != 1 {
				continue
			}
			list, ok := spec.Values[0].(*ast.CompositeLit)
			if !ok {
				return nil
			}
			slice, ok := list.Type.(*ast.ArrayType)
			if !ok || slice.Len != nil {
				return nil
			}
			if element, ok := slice.Elt.(*ast.Ident); !ok || element.Name != "Migration" {
				return nil
			}
			return list
		}
	}
	return nil
}

// checkOrder returns an error unless list names its migrations in ascending
// number, all below that of id.
func checkOrder(list *ast.CompositeLit, id string) error {
	previous := ""
	for _, element := range list.Elts {
		name, ok := migrationName(element)
		if !ok {
			return errors.New(`want every migration written as {Name: "00001_example", Up: ..., Down: ...}`)
		}
		if previous != "" && number(name) <= number(previous) {
			return fmt.Errorf("%s follows %s: list the migrations by number", name, previous)
		}
		previous = name
	}
	if previous != "" && number(previous) >= number(id) {
		return fmt.Errorf("%s is listed but has no file", previous)
	}
	return nil
}

// migrationName returns the Name in the literal element of the registry. ok
// is false when it is not a string literal that starts with a number.
func migrationName(element ast.Expr) (name string, ok bool) {
	migration, ok := element.(*ast.CompositeLit)
	if !ok {
		return "", false
	}
	for _, field := range migration.Elts {
		pair, ok := field.(*ast.KeyValueExpr)
		if !ok {
			return "", false
		}
		if key, ok := pair.Key.(*ast.Ident); !ok || key.Name != "Name" {
			continue
		}
		value, ok := pair.Value.(*ast.BasicLit)
		if !ok || value.Kind != token.STRING {
			return "", false
		}
		name, err := strconv.Unquote(value.Value)
		return name, err == nil && number(name) > 0
	}
	return "", false
}

// number returns the number a migration's name starts with, or 0.
func number(name string) int64 {
	digits, _, _ := strings.Cut(name, "_")
	n, err := strconv.ParseInt(digits, 10, 64)
	if err != nil {
		return 0
	}
	return n
}

// startsWithComma reports whether the first token of source, which can
// begin with comments, is a comma.
func startsWithComma(source []byte) bool {
	var s scanner.Scanner
	s.Init(token.NewFileSet().AddFile("", -1, len(source)), source, nil, 0)
	_, first, _ := s.Scan()
	return first == token.COMMA
}

// replaceFile gives the file at path a new body in one step, so a failure
// leaves the previous one.
func replaceFile(path string, body []byte) error {
	// A rename would replace a read-only file: open it to respect that.
	current, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	info, err := current.Stat()
	if err := errors.Join(err, current.Close()); err != nil {
		return err
	}
	// Go ignores files that start with a dot.
	next, err := os.CreateTemp(filepath.Dir(path), ".registry-*")
	if err != nil {
		return err
	}
	_, err = next.Write(body)
	err = errors.Join(err, next.Chmod(info.Mode().Perm()), next.Close())
	if err == nil {
		err = os.Rename(next.Name(), path)
	}
	if err != nil {
		return errors.Join(err, os.Remove(next.Name()))
	}
	return nil
}
