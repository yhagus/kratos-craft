package generate

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"maps"
	"slices"
	"strconv"
	"strings"
	"text/template"
	"unicode/utf8"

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
	var sources []*goSource
	for name, source := range plan.Files {
		if source.Isolated || !strings.HasSuffix(name, ".go") {
			continue
		}
		body, err := templates.Files.ReadFile(source.Path)
		if err != nil {
			return nil, err
		}
		g := &goSource{name: name, src: source, fset: token.NewFileSet()}
		if g.file, err = parser.ParseFile(g.fset, name, body, parser.ParseComments); err != nil {
			return nil, err
		}
		sources = append(sources, g)
	}
	relocate := newRelocator(plan.Relocate, sources)
	for _, g := range sources {
		if files[g.name], err = rewriteGo(g, opts, relocate); err != nil {
			return nil, err
		}
	}
	for name, source := range plan.Files {
		path := source.Path
		if !source.Isolated && strings.HasSuffix(name, ".go") {
			continue
		}
		body, err := templates.Files.ReadFile(path)
		if err != nil {
			return nil, err
		}
		switch {
		case name == "go.mod":
			body, err = moduleFile(body, opts.Module, plan.Manifest)
		case strings.HasSuffix(path, ".tmpl"):
			t, e := template.New(path).Funcs(template.FuncMap{
				// services writes the entries that belong below the
				// services key of a Compose file.
				"services": func(services map[string]map[string]any) (string, error) {
					b, err := yaml.Marshal(map[string]any{"services": services})
					return strings.TrimPrefix(string(b), "services:\n"), err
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
		if !source.Isolated && name != "go.mod" && name != "go.sum" && len(plan.Relocate) > 0 && utf8.Valid(body) {
			body = []byte(relocate.text(string(body), nil, nil, nil))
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

// gofmt prints Go files as go/format does.
var gofmt = printer.Config{Mode: printer.UseSpaces | printer.TabIndent, Tabwidth: 8}

func rewriteGo(g *goSource, opts options.Project, relocate *relocator) ([]byte, error) {
	if g.name == "cmd/server/main.go" {
		// The application name is the appName constant.
		ast.Inspect(g.file, func(n ast.Node) bool {
			spec, ok := n.(*ast.ValueSpec)
			if !ok || len(spec.Names) != 1 || spec.Names[0].Name != "appName" || len(spec.Values) != 1 {
				return true
			}
			if lit, ok := spec.Values[0].(*ast.BasicLit); ok && lit.Value == `"starter"` {
				lit.Value = strconv.Quote(opts.Name)
			}
			return true
		})
	}
	if err := relocate.rewrite(g, opts.Module); err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	// format.Node would sort the imports again, merging a group the
	// layout added into the one before it; rewrite sorted them already.
	if err := gofmt.Fprint(&buf, g.fset, g.file); err != nil {
		return nil, err
	}
	return separateGroup(g, buf.Bytes()), nil
}

func moduleFile(body []byte, module string, layers layer.Manifest) ([]byte, error) {
	f, err := modfile.Parse("go.mod", body, nil)
	if err != nil {
		return nil, err
	}
	if err := f.AddModuleStmt(module); err != nil {
		return nil, err
	}
	for _, r := range f.Require {
		if v, ok := layers.Require[r.Mod.Path]; ok && v != r.Mod.Version {
			return nil, fmt.Errorf("conflicting requirement for %s", r.Mod.Path)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(layers.Require)) {
		if err := f.AddRequire(name, layers.Require[name]); err != nil {
			return nil, err
		}
	}
	for _, dir := range layers.Isolated {
		// Package patterns such as ./... then skip any Go file in dir.
		if err := f.AddIgnore("./" + dir); err != nil {
			return nil, err
		}
	}
	f.SortBlocks()
	return f.Format()
}
