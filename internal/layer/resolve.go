package layer

import (
	"errors"
	"fmt"
	"go/token"
	"io/fs"
	"path"
	"strings"

	"github.com/yhagus/kratos-craft/internal/options"
	"github.com/yhagus/kratos-craft/templates"
)

// Source is the embedded template behind one destination file.
type Source struct {
	Path string
	// Dir is the file's directory in the Standard layer-first layout.
	Dir string
	// Package renames the package of a relocated Go file.
	Package string
	// Verbatim marks a file of an isolated directory, which is copied
	// without rendering or rewriting it.
	Verbatim bool
}

type Plan struct {
	Manifest
	Files map[string]Source
}

func Resolve(s options.Settings) (Plan, error) {
	p := Plan{Files: map[string]Source{}}
	if err := s.Validate(); err != nil {
		return p, err
	}
	// A choice that adds nothing has no directory, as with _type/api and _guide/none.
	roots := []string{
		"_base", "_type/" + s.Type, "_transport/" + s.Transport, "_db/" + s.DB, "_orm/" + s.ORM,
		// Code an access option needs for one database only, such as its GORM dialect.
		"_persistence/" + s.DB + "-" + s.ORM,
		"_pattern/" + s.Pattern, "_layout/" + s.Layout, "_ci/" + s.CI, "_guide/" + s.Guide,
		// The development environment, and the workflow of one project type in it.
		"_dev/" + s.DevEnv, "_dev/" + s.DevEnv + "-" + s.Type,
	}
	if s.Relational() {
		roots = append(roots, "_sql")
	}
	if s.UnitTests {
		roots = append(roots, "_unit")
	}
	// Layout rules apply to files in every selected layer.
	for _, root := range roots {
		if err := p.include(root); err != nil {
			return p, fmt.Errorf("%s: %w", root, err)
		}
	}
	for _, root := range roots {
		if _, err := fs.Stat(templates.Files, root); errors.Is(err, fs.ErrNotExist) {
			continue
		}
		err := fs.WalkDir(templates.Files, root, func(source string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			if source == root+"/manifest.yaml" {
				return nil
			}
			name := strings.TrimPrefix(source, root+"/")
			verbatim := p.isolates(name)
			if !verbatim {
				name = strings.TrimSuffix(name, ".tmpl")
			}
			file := Source{Path: source, Dir: path.Dir(name), Verbatim: verbatim}
			if dir, rule := p.Relocate.MoveFile(file.Dir, path.Base(name)); !verbatim && (dir != file.Dir || rule != nil) {
				if !fs.ValidPath(dir) || strings.ContainsAny(dir, "\\:") || rule != nil && !validRule(*rule) {
					return fmt.Errorf("invalid relocation of %s", name)
				}
				name = path.Join(dir, path.Base(name))
				if rule != nil {
					file.Package = rule.Package
				}
			}
			if prev, ok := p.Files[name]; ok {
				return fmt.Errorf("duplicate destination %s from %s and %s", name, prev.Path, source)
			}
			p.Files[name] = file
			return nil
		})
		if err != nil {
			return p, err
		}
	}
	return p, nil
}

func validRule(r Relocation) bool {
	if !token.IsIdentifier(r.Package) {
		return false
	}
	for from, to := range r.Rename {
		if !token.IsIdentifier(from) || !token.IsIdentifier(to) {
			return false
		}
	}
	for _, pattern := range r.Files {
		if _, err := path.Match(pattern, ""); err != nil {
			return false
		}
	}
	return true
}
