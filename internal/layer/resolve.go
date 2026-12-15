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

type Source struct {
	Path    string
	Package string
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
	// _pair holds what depends on both the database and the access option,
	// such as dialect-specific queries.
	roots := []string{
		"_base", "_transport/" + s.Transport, "_db/" + s.DB, "_orm/" + s.ORM, "_pair/" + s.DB + "-" + s.ORM,
		"_pattern/" + s.Pattern, "_layout/" + s.Layout, "_dev/" + s.DevEnv, "_ci/" + s.CI,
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
			name := strings.TrimSuffix(strings.TrimPrefix(source, root+"/"), ".tmpl")
			file := Source{Path: source}
			if move, ok := p.Relocate[path.Dir(name)]; ok {
				if !fs.ValidPath(move.Dir) || strings.ContainsAny(move.Dir, "\\:") || !token.IsIdentifier(move.Package) {
					return fmt.Errorf("invalid relocation of %s", name)
				}
				name = path.Join(move.Dir, path.Base(name))
				file.Package = move.Package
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
