package generate

import (
	"bytes"
	"go/format"
	"go/parser"
	"go/token"
	"io/fs"
	"strconv"
	"strings"

	"github.com/yhagus/kratos-craft/internal/options"
	"github.com/yhagus/kratos-craft/templates"
)

const sourceModule = "example.com/starter"

func Render(opts options.Project) (map[string][]byte, error) {
	files := make(map[string][]byte)
	err := fs.WalkDir(templates.Files, "_base", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		body, err := templates.Files.ReadFile(path)
		if err != nil {
			return err
		}
		name := strings.TrimPrefix(path, "_base/")
		switch {
		case name == "go.mod.tmpl":
			name = "go.mod"
			body = bytes.Replace(body, []byte("module "+sourceModule), []byte("module "+opts.Module), 1)
		case strings.HasSuffix(name, ".go"):
			if name == "cmd/server/main.go" {
				body = bytes.Replace(body, []byte(`kratos.Name("starter")`), []byte("kratos.Name("+strconv.Quote(opts.Name)+")"), 1)
			}
			body, err = rewriteImports(name, body, opts.Module)
			if err != nil {
				return err
			}
		}
		files[name] = body
		return nil
	})
	return files, err
}

func rewriteImports(name string, body []byte, module string) ([]byte, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, name, body, parser.ParseComments)
	if err != nil {
		return nil, err
	}
	for _, spec := range file.Imports {
		path, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			return nil, err
		}
		if suffix, ok := strings.CutPrefix(path, sourceModule+"/"); ok {
			spec.Path.Value = strconv.Quote(module + "/" + suffix)
		}
	}
	var buf bytes.Buffer
	if err := format.Node(&buf, fset, file); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
