package generate

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"
	"text/template"

	"go.yaml.in/yaml/v3"
	"golang.org/x/mod/modfile"

	"github.com/yhagus/kratos-craft/internal/layer"
	"github.com/yhagus/kratos-craft/internal/options"
	"github.com/yhagus/kratos-craft/templates"
)

const sourceModule = "example.com/starter"

func Render(opts options.Project) (map[string][]byte, error) {
	files := make(map[string][]byte)
	plan, err := layer.Resolve(opts.Settings)
	if err != nil {
		return nil, err
	}
	for name, source := range plan.Files {
		path := source.Path
		body, err := templates.Files.ReadFile(path)
		if err != nil {
			return nil, err
		}
		switch {
		case name == "go.mod":
			body, err = moduleFile(body, opts.Module, plan.Require)
		case strings.HasSuffix(name, ".go"):
			body, err = rewriteGo(name, body, opts, source.Package, plan.Relocate)
		case strings.HasSuffix(path, ".tmpl"):
			t, e := template.New(path).Funcs(template.FuncMap{
				"compose": func(services map[string]map[string]any) (string, error) {
					b, err := yaml.Marshal(map[string]any{"services": services})
					return string(b), err
				},
			}).Option("missingkey=error").Parse(string(body))
			if e != nil {
				return nil, e
			}
			var buf bytes.Buffer
			err = t.Execute(&buf, struct {
				options.Project
				layer.Manifest
			}{opts, plan.Manifest})
			body = buf.Bytes()
		}
		if err != nil {
			return nil, err
		}
		files[name] = body
	}
	if _, ok := files[".env.example"]; ok {
		if _, exists := files[".env"]; exists {
			return nil, fmt.Errorf("duplicate destination .env reserved for local credentials")
		}
		files[".env"] = nil
	}
	return files, nil
}

func rewriteGo(name string, body []byte, opts options.Project, pkg string, moves map[string]layer.Relocation) ([]byte, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, name, body, parser.ParseComments)
	if err != nil {
		return nil, err
	}
	if pkg != "" {
		if strings.HasSuffix(file.Name.Name, "_test") {
			pkg += "_test"
		}
		file.Name.Name = pkg
	}
	if name == "cmd/server/main.go" {
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) != 1 {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "Name" {
				return true
			}
			ident, ok := sel.X.(*ast.Ident)
			if ok && ident.Name == "kratos" {
				if lit, ok := call.Args[0].(*ast.BasicLit); ok && lit.Value == `"starter"` {
					lit.Value = strconv.Quote(opts.Name)
				}
			}
			return true
		})
	}
	for _, spec := range file.Imports {
		importPath, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			return nil, err
		}
		if suffix, ok := strings.CutPrefix(importPath, sourceModule+"/"); ok {
			if move, ok := moves[suffix]; ok {
				if spec.Name == nil && path.Base(suffix) != move.Package {
					spec.Name = ast.NewIdent(path.Base(suffix))
				}
				suffix = move.Dir
			}
			spec.Path.Value = strconv.Quote(opts.Module + "/" + suffix)
		}
	}
	var buf bytes.Buffer
	if err := format.Node(&buf, fset, file); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func moduleFile(body []byte, module string, require map[string]string) ([]byte, error) {
	f, err := modfile.Parse("go.mod", body, nil)
	if err != nil {
		return nil, err
	}
	if err := f.AddModuleStmt(module); err != nil {
		return nil, err
	}
	for _, r := range f.Require {
		if v, ok := require[r.Mod.Path]; ok && v != r.Mod.Version {
			return nil, fmt.Errorf("conflicting requirement for %s", r.Mod.Path)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(require)) {
		if err := f.AddRequire(name, require[name]); err != nil {
			return nil, err
		}
	}
	f.SortBlocks()
	return f.Format()
}
