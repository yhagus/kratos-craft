package generate

import (
	"bytes"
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
	// group holds the imports the layout adds to a file without module
	// imports, which print as a group of their own.
	group []ast.Spec
}

// pkgKey identifies a destination package: its directory and the package
// clause of its files, so a directory's external tests stay separate.
func (g *goSource) pkgKey() string {
	return path.Dir(g.name) + " " + g.file.Name.Name
}

// relocator rewrites shared sources written for the Standard layer-first
// layout into the selected layout: package clauses, import paths and
// qualifiers, renamed identifiers, references between the parts of a split
// package, and path and identifier mentions in comments and documentation.
// It derives every change from the layout's relocation rules, so files
// added by any layer move without listing them.
type relocator struct {
	moves layer.Relocations
	// decls holds the package-level names of each destination package and
	// idents every name its files declare or refer to in a scope, leaving
	// out struct fields, interface methods and selected names, which a
	// rename cannot shadow.
	decls, idents map[string]map[string]bool
	// paths lists the relocated directories, longest first.
	paths []string
	// packages maps the original name of each relocated package to its
	// directory in the Standard layout.
	packages map[string]string
	// symbols maps each relocated package's directory to its package-level
	// names and the package each one moves to: a Split entry or the rule.
	symbols map[string]map[string]*layer.Relocation
}

func newRelocator(moves layer.Relocations, sources []*goSource) *relocator {
	r := &relocator{
		moves:    moves,
		decls:    map[string]map[string]bool{},
		idents:   map[string]map[string]bool{},
		paths:    slices.SortedFunc(maps.Keys(moves), func(a, b string) int { return cmp.Compare(len(b), len(a)) }),
		packages: map[string]string{},
		symbols:  map[string]map[string]*layer.Relocation{},
	}
	for _, dir := range r.paths {
		if _, rule := moves.Move(dir); rule != nil {
			r.packages[path.Base(dir)] = dir
			r.symbols[dir] = map[string]*layer.Relocation{}
		}
	}
	for _, g := range sources {
		key := g.pkgKey()
		if r.decls[key] == nil {
			r.decls[key], r.idents[key] = map[string]bool{}, map[string]bool{}
		}
		names := topLevel(g.file)
		for name := range names {
			r.decls[key][name] = true
		}
		for name := range scoped(g.file) {
			r.idents[key][name] = true
		}
		if symbols := r.symbols[g.src.Dir]; symbols != nil && !strings.HasSuffix(g.file.Name.Name, "_test") {
			_, part := moves.MoveFile(g.src.Dir, path.Base(g.name))
			for name := range names {
				symbols[name] = part
			}
		}
	}
	return r
}

// reference is an identifier that becomes a qualified reference to the
// package part: a package qualifier, or a name the file's own package
// declared before a Split moved it to another package.
type reference struct {
	ident *ast.Ident
	part  *layer.Relocation
	// src is the directory of the part's original package.
	src string
	// name is the identifier after the qualifier, set for an unqualified
	// reference only.
	name string
}

// rewrite applies the layout to one file whose package clause and module
// imports still read as in the Standard layout.
func (r *relocator) rewrite(g *goSource, module string) error {
	f, key := g.file, g.pkgKey()
	fileIdents := map[string]int{}
	selectors := map[*ast.Ident]bool{}
	// fieldKeys holds the keys of struct literals, which name fields, and
	// mapKeys those of map literals, which are values.
	fieldKeys, mapKeys := map[*ast.Ident]bool{}, map[*ast.Ident]bool{}
	ast.Inspect(f, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.Ident:
			fileIdents[n.Name]++
		case *ast.SelectorExpr:
			selectors[n.Sel] = true
		case *ast.CompositeLit:
			keys := fieldKeys
			if _, ok := n.Type.(*ast.MapType); ok {
				keys = mapKeys
			}
			for _, elt := range n.Elts {
				if kv, ok := elt.(*ast.KeyValueExpr); ok {
					if id, ok := kv.Key.(*ast.Ident); ok {
						keys[id] = true
					}
				}
			}
		}
		return true
	})
	// The parser leaves unresolved the identifiers that refer to package
	// qualifiers and to names declared in the package's other files.
	unresolved := map[*ast.Ident]bool{}
	for _, id := range f.Unresolved {
		unresolved[id] = true
	}

	// own is the package the file joins and members the names its original
	// package declared, when that package is relocated.
	var own *layer.Relocation
	var members map[string]*layer.Relocation
	if _, rule := r.moves.Move(g.src.Dir); rule != nil {
		_, own = r.moves.MoveFile(g.src.Dir, path.Base(g.name))
		if !strings.HasSuffix(f.Name.Name, "_test") {
			members = r.symbols[g.src.Dir]
			for from, to := range own.Rename {
				if r.idents[key][to] {
					return fmt.Errorf("%s: renaming %s to %s collides with an existing identifier", g.name, from, to)
				}
			}
		}
	}
	if g.src.Package != "" {
		pkg := g.src.Package
		if strings.HasSuffix(f.Name.Name, "_test") {
			pkg += "_test"
		}
		f.Name.Name = pkg
	}

	var refs []reference
	if members != nil {
		var err error
		if refs, err = r.splitMembers(g, own, members, selectors, fieldKeys, mapKeys, unresolved); err != nil {
			return err
		}
	}

	// imported maps the name of each import of a relocated package to that
	// package's directory; those imports give way to the parts the file uses.
	imported := map[string]string{}
	var replaced []*ast.ImportSpec
	for _, spec := range f.Imports {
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
		name := path.Base(suffix)
		if spec.Name != nil {
			name = spec.Name.Name
		}
		imported[name] = suffix
		replaced = append(replaced, spec)
	}
	var err error
	ast.Inspect(f, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok || err != nil {
			return err == nil
		}
		x, ok := sel.X.(*ast.Ident)
		if !ok || !unresolved[x] {
			return true
		}
		dir, ok := imported[x.Name]
		if !ok {
			return true
		}
		part := r.symbols[dir][sel.Sel.Name]
		if part == nil {
			err = fmt.Errorf("%s: %s.%s is not declared in %s", g.name, x.Name, sel.Sel.Name, dir)
			return false
		}
		if part.Dir == path.Dir(g.name) {
			err = fmt.Errorf("%s: %s.%s moves into the file's own package", g.name, x.Name, sel.Sel.Name)
			return false
		}
		sel.Sel.Name = cmp.Or(part.Rename[sel.Sel.Name], sel.Sel.Name)
		refs = append(refs, reference{ident: x, part: part, src: dir})
		return false
	})
	if err != nil {
		return err
	}

	names := r.importNames(g, refs, fileIdents, replaced)
	for _, ref := range refs {
		if ref.name == "" {
			ref.ident.Name = names[ref.part.Dir]
			continue
		}
		// go/printer prints an identifier's name as it stands, so the
		// identifier becomes the qualified reference without rebuilding
		// its parent node. Nothing reads the name after this point.
		ref.ident.Name = names[ref.part.Dir] + "." + ref.name
	}
	addImports(g, module, names, refs, replaced)

	for _, group := range f.Comments {
		for _, c := range group.List {
			c.Text = r.text(c.Text, names, own, members)
		}
	}
	// New import paths and the module path may change the order within an
	// import group; keep each group sorted, as goimports expects.
	ast.SortImports(g.fset, f)
	appendGroup(g)
	return nil
}

// splitMembers renames the identifiers of a file in a relocated package
// that refer to the package's own names, and returns those that a Split
// moves out of the file's package, to be qualified.
func (r *relocator) splitMembers(g *goSource, own *layer.Relocation, members map[string]*layer.Relocation,
	selectors, fieldKeys, mapKeys, unresolved map[*ast.Ident]bool) ([]reference, error) {
	f := g.file
	for _, decl := range f.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv == nil {
			continue
		}
		recv := fn.Recv.List[0].Type
		if star, ok := recv.(*ast.StarExpr); ok {
			recv = star.X
		}
		if id, ok := recv.(*ast.Ident); ok && members[id.Name] != nil && members[id.Name].Dir != own.Dir {
			return nil, fmt.Errorf("%s: method %s.%s must move with its type to %s", g.name, id.Name, fn.Name.Name, members[id.Name].Dir)
		}
	}
	var refs []reference
	var err error
	ast.Inspect(f, func(n ast.Node) bool {
		id, ok := n.(*ast.Ident)
		if !ok || err != nil || selectors[id] || fieldKeys[id] {
			return err == nil
		}
		part := members[id.Name]
		if part == nil {
			return true
		}
		// A package-level name declared in another file, a map key naming
		// one, or the declaration or use of one declared in this file;
		// locals that shadow them resolve to their own objects.
		pkgLevel := unresolved[id] || mapKeys[id] && id.Obj == nil || id.Obj != nil && f.Scope.Lookup(id.Name) == id.Obj
		if !pkgLevel {
			return true
		}
		name := cmp.Or(part.Rename[id.Name], id.Name)
		if part.Dir == own.Dir {
			id.Name = name
			return true
		}
		if !token.IsExported(id.Name) {
			err = fmt.Errorf("%s: unexported %s moves to %s", g.name, id.Name, part.Dir)
			return false
		}
		refs = append(refs, reference{ident: id, part: part, src: g.src.Dir, name: name})
		return true
	})
	return refs, err
}

// importNames chooses the name the file imports each referenced package
// part by: its package name, unless the file or its package uses that name
// already, then the name followed by its original package's, such as
// userbiz. Parts that share a package name, and names still taken, join
// the part's directory instead, such as userservice for
// internal/user/service.
func (r *relocator) importNames(g *goSource, refs []reference, fileIdents map[string]int, replaced []*ast.ImportSpec) map[string]string {
	// Qualifiers of the replaced imports give their names up.
	for _, ref := range refs {
		if ref.name == "" {
			fileIdents[ref.ident.Name]--
		}
	}
	refOf := map[string]reference{}
	shared := map[string]int{}
	for _, ref := range refs {
		if _, ok := refOf[ref.part.Dir]; !ok {
			refOf[ref.part.Dir] = ref
			shared[ref.part.Package]++
		}
	}
	used := map[string]bool{}
	for _, spec := range g.file.Imports {
		if slices.Contains(replaced, spec) {
			continue
		}
		if spec.Name != nil {
			used[spec.Name.Name] = true
		} else if p, err := strconv.Unquote(spec.Path.Value); err == nil {
			used[path.Base(p)] = true
		}
	}
	free := func(name string) bool {
		return fileIdents[name] <= 0 && !r.decls[g.pkgKey()][name] && name != g.file.Name.Name && !used[name]
	}
	names := map[string]string{}
	for _, dir := range slices.Sorted(maps.Keys(refOf)) {
		ref := refOf[dir]
		var candidates []string
		if pkg, original := ref.part.Package, path.Base(ref.src); shared[pkg] == 1 {
			candidates = append(candidates, pkg)
			if pkg != original {
				candidates = append(candidates, pkg+original)
			}
		}
		joined := strings.Map(func(c rune) rune {
			if c == '/' || c == '-' || c == '.' {
				return -1
			}
			return c
		}, strings.TrimPrefix(dir, "internal/"))
		candidates = append(candidates, joined)
		name := joined
		for i := 2; !free(name); i++ {
			name = joined + strconv.Itoa(i)
		}
		for _, c := range candidates {
			if free(c) {
				name = c
				break
			}
		}
		used[name] = true
		names[dir] = name
	}
	return names
}

// addImports replaces the file's imports of relocated packages with
// imports of the parts it refers to. They take the place of the replaced
// import or join the file's other module imports, keeping their group. A
// file without either receives them as a group of its own, added after
// sorting by appendGroup.
func addImports(g *goSource, module string, names map[string]string, refs []reference, replaced []*ast.ImportSpec) {
	f := g.file
	var specs []ast.Spec
	added := map[string]bool{}
	for _, ref := range refs {
		if added[ref.part.Dir] {
			continue
		}
		added[ref.part.Dir] = true
		spec := &ast.ImportSpec{Path: &ast.BasicLit{Kind: token.STRING, Value: strconv.Quote(module + "/" + ref.part.Dir)}}
		if names[ref.part.Dir] != ref.part.Package {
			spec.Name = &ast.Ident{Name: names[ref.part.Dir]}
		}
		specs = append(specs, spec)
	}
	f.Imports = slices.DeleteFunc(f.Imports, func(s *ast.ImportSpec) bool { return slices.Contains(replaced, s) })
	if len(specs) == 0 {
		removeSpecs(f, replaced)
		return
	}
	// The new imports take the place of the replaced ones, so sorting keeps
	// them in their group, or else join the group of another module import.
	var at ast.Spec
	switch anchor := slices.IndexFunc(f.Imports, func(s *ast.ImportSpec) bool {
		p, err := strconv.Unquote(s.Path.Value)
		return err == nil && strings.HasPrefix(p, module+"/")
	}); {
	case len(replaced) > 0:
		at = replaced[0]
	case anchor >= 0:
		at = f.Imports[anchor]
	default:
		removeSpecs(f, replaced)
		g.group = specs
		return
	}
	// Each new import takes the slot and line of a replaced one, extras
	// that of the first, so the specs stay in line order for sorting.
	slot := map[ast.Spec][]ast.Spec{}
	for i, s := range specs {
		owner := at
		if i < len(replaced) {
			owner = replaced[i]
		}
		setImportPos(s.(*ast.ImportSpec), owner.Pos())
		slot[owner] = append(slot[owner], s)
		f.Imports = append(f.Imports, s.(*ast.ImportSpec))
	}
	for _, d := range f.Decls {
		d, ok := d.(*ast.GenDecl)
		if !ok || d.Tok != token.IMPORT {
			continue
		}
		var out []ast.Spec
		for _, s := range d.Specs {
			if !slices.Contains(replaced, s.(*ast.ImportSpec)) {
				out = append(out, s)
			}
			out = append(out, slot[s]...)
		}
		if slices.Contains(d.Specs, at) && !d.Lparen.IsValid() {
			d.Lparen, d.Rparen = d.TokPos, at.End()
		}
		d.Specs = out
	}
	// Lines of replaced imports no new one took would print as blank
	// lines that split the group: drop them, the last first.
	file := g.fset.File(f.Pos())
	for i := len(replaced) - 1; i >= len(specs); i-- {
		file.MergeLine(file.Line(replaced[i].Pos()) - 1)
	}
}

func removeSpecs(f *ast.File, specs []*ast.ImportSpec) {
	for _, d := range f.Decls {
		if d, ok := d.(*ast.GenDecl); ok && d.Tok == token.IMPORT {
			d.Specs = slices.DeleteFunc(d.Specs, func(s ast.Spec) bool { return slices.Contains(specs, s.(*ast.ImportSpec)) })
		}
	}
}

func setImportPos(spec *ast.ImportSpec, pos token.Pos) {
	spec.Path.ValuePos = pos
	if spec.Name != nil {
		spec.Name.NamePos = pos
	}
}

// appendGroup adds the imports addImports set aside, sorted, after the
// file's last import. The printer puts them on lines of their own;
// separateGroup then sets them apart with a blank line.
func appendGroup(g *goSource) {
	if len(g.group) == 0 {
		return
	}
	f := g.file
	slices.SortFunc(g.group, func(a, b ast.Spec) int {
		return strings.Compare(a.(*ast.ImportSpec).Path.Value, b.(*ast.ImportSpec).Path.Value)
	})
	var decl *ast.GenDecl
	for _, d := range f.Decls {
		if d, ok := d.(*ast.GenDecl); ok && d.Tok == token.IMPORT {
			decl = d
		}
	}
	if decl == nil {
		decl = &ast.GenDecl{TokPos: f.Name.End(), Tok: token.IMPORT}
		f.Decls = slices.Insert(f.Decls, 0, ast.Decl(decl))
	}
	pos := decl.TokPos
	if n := len(decl.Specs); n > 0 {
		pos = decl.Specs[n-1].Pos()
	}
	for _, s := range g.group {
		setImportPos(s.(*ast.ImportSpec), pos)
		f.Imports = append(f.Imports, s.(*ast.ImportSpec))
	}
	if !decl.Lparen.IsValid() {
		decl.Lparen, decl.Rparen = decl.TokPos, pos
	}
	decl.Specs = append(decl.Specs, g.group...)
}

// separateGroup inserts a blank line before the group appendGroup added
// to the formatted file src.
func separateGroup(g *goSource, src []byte) []byte {
	if len(g.group) == 0 {
		return src
	}
	first := g.group[0].(*ast.ImportSpec)
	line := first.Path.Value
	if first.Name != nil {
		line = first.Name.Name + " " + line
	}
	i := bytes.Index(src, []byte("\n\t"+line+"\n"))
	if i < 0 {
		return src
	}
	return slices.Concat(src[:i+1], []byte("\n"), src[i+1:])
}

var qualified = regexp.MustCompile(`\b([a-z][a-z0-9]*)\.([A-Z]\w*)`)

var renamable = regexp.MustCompile(`\b[A-Za-z_]\w*\b`)

// text rewrites documentation for the layout: mentions of relocated
// directories, such as internal/data/queries, move with them, and
// qualified identifiers of a relocated package, such as biz.UserRepo, take
// the qualifier and name of the package they move to. names holds the
// file's import names of the parts it refers to. In a file of a relocated
// package, own is the package it joins and members the names of its
// original package: their renamed mentions follow, qualified when they
// moved elsewhere.
func (r *relocator) text(s string, names map[string]string, own *layer.Relocation, members map[string]*layer.Relocation) string {
	s = r.movePaths(s)
	mention := func(part *layer.Relocation, ident string) string {
		name := cmp.Or(part.Rename[ident], ident)
		if own != nil && part.Dir == own.Dir {
			return name
		}
		return cmp.Or(names[part.Dir], part.Package) + "." + name
	}
	var b strings.Builder
	last := 0
	for _, m := range qualified.FindAllStringSubmatchIndex(s, -1) {
		pkg, ident := s[m[2]:m[3]], s[m[4]:m[5]]
		dir, ok := r.packages[pkg]
		if !ok || m[0] > 0 && pathByte(s[m[0]-1]) {
			continue
		}
		part := r.symbols[dir][ident]
		if part == nil {
			_, part = r.moves.Move(dir)
		}
		b.WriteString(s[last:m[0]])
		b.WriteString(mention(part, ident))
		last = m[1]
	}
	s = b.String() + s[last:]
	if len(members) > 0 {
		s = renamable.ReplaceAllStringFunc(s, func(m string) string {
			if part := members[m]; part != nil && part.Rename[m] != "" {
				return mention(part, m)
			}
			return m
		})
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

// scoped returns the names f declares or refers to in a scope: every
// identifier except struct field and interface method names, composite
// literal keys and the names selectors pick.
func scoped(f *ast.File) map[string]bool {
	skip := map[*ast.Ident]bool{}
	ast.Inspect(f, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.SelectorExpr:
			skip[n.Sel] = true
		case *ast.KeyValueExpr:
			if id, ok := n.Key.(*ast.Ident); ok {
				skip[id] = true
			}
		case *ast.StructType:
			for _, field := range n.Fields.List {
				for _, id := range field.Names {
					skip[id] = true
				}
			}
		case *ast.InterfaceType:
			for _, field := range n.Methods.List {
				for _, id := range field.Names {
					skip[id] = true
				}
			}
		}
		return true
	})
	names := map[string]bool{}
	ast.Inspect(f, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && !skip[id] {
			names[id.Name] = true
		}
		return true
	})
	return names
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
