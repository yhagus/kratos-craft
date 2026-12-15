package generate

import (
	"cmp"
	"fmt"
	"go/ast"
	"go/token"
	"maps"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/yhagus/kratos-craft/internal/layer"
)

// goSource is one parsed Go template with the destination it renders to.
type goSource struct {
	name string
	src  layer.Source
	fset *token.FileSet
	file *ast.File
}

// pkgKey identifies a destination package: its directory and the package
// clause of its files, so a directory's external tests stay separate.
func (g *goSource) pkgKey() string {
	return path.Dir(g.name) + " " + g.file.Name.Name
}

// relocator rewrites shared sources written for the Standard layer-first
// layout into the selected layout: package clauses, import paths and
// qualifiers, renamed identifiers, and path and identifier mentions in
// comments and documentation. It derives every change from the layout's
// relocation rules, so files added by any layer move without listing them.
type relocator struct {
	moves layer.Relocations
	// decls holds the package-level names of each destination package and
	// idents every identifier its files mention.
	decls, idents map[string]map[string]bool
	// paths lists the relocated directories, longest first.
	paths []string
	// packages maps the original name of each relocated package to its rule.
	packages map[string]*layer.Relocation
}

func newRelocator(moves layer.Relocations, sources []*goSource) *relocator {
	r := &relocator{
		moves:    moves,
		decls:    map[string]map[string]bool{},
		idents:   map[string]map[string]bool{},
		paths:    slices.SortedFunc(maps.Keys(moves), func(a, b string) int { return cmp.Compare(len(b), len(a)) }),
		packages: map[string]*layer.Relocation{},
	}
	for _, dir := range r.paths {
		if _, rule := moves.Move(dir); rule != nil {
			r.packages[path.Base(dir)] = rule
		}
	}
	for _, g := range sources {
		key := g.pkgKey()
		if r.decls[key] == nil {
			r.decls[key], r.idents[key] = map[string]bool{}, map[string]bool{}
		}
		for name := range topLevel(g.file) {
			r.decls[key][name] = true
		}
		ast.Inspect(g.file, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok {
				r.idents[key][id.Name] = true
			}
			return true
		})
	}
	return r
}

// rewrite applies the layout to one file whose package clause and module
// imports still read as in the Standard layout.
func (r *relocator) rewrite(g *goSource, module string) error {
	key := g.pkgKey()
	fileIdents := map[string]bool{}
	selectors := map[*ast.Ident]bool{}
	ast.Inspect(g.file, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.Ident:
			fileIdents[n.Name] = true
		case *ast.SelectorExpr:
			selectors[n.Sel] = true
		}
		return true
	})

	// Identifiers the file's own package renames.
	var own map[string]string
	if _, rule := r.moves.Move(g.src.Dir); rule != nil && !strings.HasSuffix(g.file.Name.Name, "_test") {
		own = rule.Rename
		for from, to := range own {
			if r.idents[key][to] {
				return fmt.Errorf("%s: renaming %s to %s collides with an existing identifier", g.name, from, to)
			}
		}
	}
	if g.src.Package != "" {
		pkg := g.src.Package
		if strings.HasSuffix(g.file.Name.Name, "_test") {
			pkg += "_test"
		}
		g.file.Name.Name = pkg
	}

	// qualifiers maps each relocated package's original name to the name this
	// file refers to it by, with the identifiers that package renames.
	type target struct {
		name   string
		rename map[string]string
	}
	qualifiers := map[string]target{}
	for _, spec := range g.file.Imports {
		importPath, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			return err
		}
		suffix, ok := strings.CutPrefix(importPath, sourceModule+"/")
		if !ok {
			continue
		}
		moved, rule := r.moves.Move(suffix)
		spec.Path.Value = strconv.Quote(module + "/" + moved)
		if rule == nil || spec.Name != nil && (spec.Name.Name == "_" || spec.Name.Name == ".") {
			continue
		}
		original := path.Base(suffix)
		name := original
		switch {
		case spec.Name != nil:
			name = spec.Name.Name
		case rule.Package == original:
		case r.decls[key][rule.Package] || fileIdents[rule.Package]:
			// The new package name is taken here: keep the original one as the alias.
			// It takes the path's position so the import stays in its group.
			spec.Name = &ast.Ident{Name: original, NamePos: spec.Path.ValuePos}
		default:
			name = rule.Package
		}
		qualifiers[original] = target{name, rule.Rename}
	}

	ast.Inspect(g.file, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.SelectorExpr:
			x, ok := n.X.(*ast.Ident)
			if !ok {
				return true
			}
			if q, ok := qualifiers[x.Name]; ok {
				x.Name = q.name
				if to, ok := q.rename[n.Sel.Name]; ok {
					n.Sel.Name = to
				}
				return false
			}
		case *ast.Ident:
			if to, ok := own[n.Name]; ok && !selectors[n] {
				n.Name = to
			}
		}
		return true
	})

	commentQualifiers := map[string]string{}
	for original, q := range qualifiers {
		commentQualifiers[original] = q.name
	}
	for _, group := range g.file.Comments {
		for _, c := range group.List {
			c.Text = r.text(c.Text, commentQualifiers, own)
		}
	}
	// New import paths and the module path may change the order within an
	// import group; keep each group sorted, as goimports expects.
	ast.SortImports(g.fset, g.file)
	return nil
}

var qualified = regexp.MustCompile(`\b([a-z][a-z0-9]*)\.([A-Z]\w*)`)

var renamable = regexp.MustCompile(`\b[A-Za-z_]\w*\b`)

// text rewrites documentation for the layout: mentions of relocated
// directories, such as internal/data/queries, move with them, and
// qualified identifiers of a relocated package, such as biz.UserRepo, take
// its new qualifier and name. qualifiers overrides the qualifier of a
// package, and own renames unqualified identifiers.
func (r *relocator) text(s string, qualifiers map[string]string, own map[string]string) string {
	s = r.movePaths(s)
	var b strings.Builder
	last := 0
	for _, m := range qualified.FindAllStringSubmatchIndex(s, -1) {
		pkg, ident := s[m[2]:m[3]], s[m[4]:m[5]]
		rule, ok := r.packages[pkg]
		if !ok || m[0] > 0 && pathByte(s[m[0]-1]) {
			continue
		}
		b.WriteString(s[last:m[0]])
		b.WriteString(cmp.Or(qualifiers[pkg], rule.Package) + "." + cmp.Or(rule.Rename[ident], ident))
		last = m[1]
	}
	s = b.String() + s[last:]
	if len(own) > 0 {
		s = renamable.ReplaceAllStringFunc(s, func(m string) string { return cmp.Or(own[m], m) })
	}
	return s
}

// movePaths replaces each whole-path mention of a relocated directory, or
// of a path inside one, with its new location.
func (r *relocator) movePaths(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		if i == 0 || !pathByte(s[i-1]) {
			if dir, ok := r.pathAt(s[i:]); ok {
				moved, _ := r.moves.Move(dir)
				b.WriteString(moved)
				i += len(dir)
				continue
			}
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

func (r *relocator) pathAt(s string) (string, bool) {
	for _, dir := range r.paths {
		if !strings.HasPrefix(s, dir) {
			continue
		}
		if rest := s[len(dir):]; rest == "" || !nameByte(rest[0]) {
			return dir, true
		}
	}
	return "", false
}

// pathByte reports whether c can precede a path segment inside a longer
// path or identifier.
func pathByte(c byte) bool { return nameByte(c) || c == '/' || c == '.' }

func nameByte(c byte) bool {
	return c == '_' || c == '-' || '0' <= c && c <= '9' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z'
}

// topLevel returns the names a file declares at package level.
func topLevel(f *ast.File) map[string]bool {
	names := map[string]bool{}
	for _, decl := range f.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			if d.Recv == nil {
				names[d.Name.Name] = true
			}
		case *ast.GenDecl:
			for _, spec := range d.Specs {
				switch s := spec.(type) {
				case *ast.TypeSpec:
					names[s.Name.Name] = true
				case *ast.ValueSpec:
					for _, n := range s.Names {
						names[n.Name] = true
					}
				}
			}
		}
	}
	return names
}
