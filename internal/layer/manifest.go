package layer

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"reflect"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/yhagus/kratos-craft/templates"
)

// Relocation moves one package of the Standard layer-first layout, with the
// directories nested in it, to Dir.
type Relocation struct {
	Dir string
	// Package names the moved package; empty keeps the base name of Dir.
	// Nested packages keep their names.
	Package string
	// Rename maps package-level identifiers of the moved package to their
	// names in the new layout, such as UserRepo to Repository.
	Rename map[string]string
	// Split divides the package by file name: a file matching the Files of
	// an entry moves to that entry's package, and every other file follows
	// this rule. The directories nested in the package follow this rule too.
	Split []Relocation
	// Files lists the path.Match patterns of the file names a Split entry
	// takes, such as user_*.go.
	Files []string
}

// Relocations maps package directories of the Standard layout to their
// place in the selected layout.
type Relocations map[string]Relocation

// Move returns the directory dir moves to and, when dir is itself a
// relocated package rather than nested in one, its rule. A dir outside
// every relocation stays where it is.
func (r Relocations) Move(dir string) (string, *Relocation) {
	for parent := dir; parent != "."; parent = path.Dir(parent) {
		rule, ok := r[parent]
		if !ok {
			continue
		}
		moved := rule.Dir + strings.TrimPrefix(dir, parent)
		if parent != dir {
			return moved, nil
		}
		return moved, rule.defaulted()
	}
	return dir, nil
}

// MoveFile returns the directory the file named name in dir moves to and,
// when dir is a relocated package, the rule of the package the file joins:
// the Split entry whose Files match name, or the package's own rule. A test
// file follows the file it tests: auth_test.go joins the package of auth.go.
func (r Relocations) MoveFile(dir, name string) (string, *Relocation) {
	moved, rule := r.Move(dir)
	if rule == nil {
		return moved, nil
	}
	if tested, ok := strings.CutSuffix(name, "_test.go"); ok {
		name = tested + ".go"
	}
	for _, part := range rule.Split {
		for _, pattern := range part.Files {
			if ok, _ := path.Match(pattern, name); ok {
				return part.Dir, part.defaulted()
			}
		}
	}
	return moved, rule
}

func (r Relocation) defaulted() *Relocation {
	if r.Package == "" {
		r.Package = path.Base(r.Dir)
	}
	return &r
}

type Manifest struct {
	Relocate    Relocations
	Require     map[string]string
	Environment map[string]string
	// Container replaces Environment entries when the application runs as a
	// Compose service and reaches its dependencies by service name.
	Container map[string]string
	Services  map[string]map[string]any
	Targets   map[string]string
	Sections  map[string]string
	// Isolated lists top-level directories that hold a package of their own
	// in another language, such as web. Their files are copied as they are,
	// and the backend's tools stay out of them.
	Isolated []string
}

// isolates reports whether the file named name is in an isolated directory.
func (m *Manifest) isolates(name string) bool {
	dir, _, nested := strings.Cut(name, "/")
	return nested && slices.Contains(m.Isolated, dir)
}

func (m *Manifest) include(root string) error {
	body, err := templates.Files.ReadFile(root + "/manifest.yaml")
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var next Manifest
	decoder := yaml.NewDecoder(bytes.NewReader(body))
	decoder.KnownFields(true)
	if err := decoder.Decode(&next); err != nil {
		return err
	}
	m.Isolated = append(m.Isolated, next.Isolated...)
	return errors.Join(
		merge("relocate", (*map[string]Relocation)(&m.Relocate), next.Relocate),
		merge("require", &m.Require, next.Require),
		merge("environment", &m.Environment, next.Environment),
		merge("container", &m.Container, next.Container),
		merge("services", &m.Services, next.Services),
		merge("targets", &m.Targets, next.Targets),
		merge("sections", &m.Sections, next.Sections),
	)
}

func merge[T any](group string, dst *map[string]T, src map[string]T) error {
	if *dst == nil {
		*dst = make(map[string]T)
	}
	for k, v := range src {
		if prev, ok := (*dst)[k]; ok && !reflect.DeepEqual(v, prev) {
			return fmt.Errorf("conflicting %s contribution %q", group, k)
		}
		(*dst)[k] = v
	}
	return nil
}
