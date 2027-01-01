//go:build ignore

// Command test-packages lists the packages in each requested suite and
// rejects suites that contain only helpers. Discovery must not run TestMain
// or initialize an application's test services.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"go/ast"
	"go/doc"
	"go/parser"
	"go/token"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

type testPackage struct {
	Dir, ImportPath           string
	Module                    struct{ Path string }
	TestGoFiles, XTestGoFiles []string
}

func main() {
	log.SetFlags(0)
	race := flag.Bool("race", false, "select files for go test -race")
	flag.Parse()
	if flag.NArg() == 0 {
		log.Fatal("usage: test-packages.sh [-race] feature | unit")
	}
	args := []string{"list", "-json=Dir,ImportPath,Module,TestGoFiles,XTestGoFiles"}
	if *race {
		args = append(args, "-race")
	}
	cmd := exec.Command("go", append(args, "./...")...)
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		log.Fatal(err)
	}
	packages := map[string][]string{}
	found := map[string]bool{}
	dec := json.NewDecoder(bytes.NewReader(out))
	for dec.More() {
		var p testPackage
		if err := dec.Decode(&p); err != nil {
			log.Fatal(err)
		}
		if len(p.TestGoFiles)+len(p.XTestGoFiles) == 0 {
			continue
		}
		suite := "unit"
		if strings.HasPrefix(p.ImportPath+"/", p.Module.Path+"/tests/") {
			suite = "feature"
		}
		packages[suite] = append(packages[suite], p.ImportPath)
		if !found[suite] {
			found[suite] = p.hasTests()
		}
	}
	for _, suite := range flag.Args() {
		if !found[suite] {
			log.Fatalf("No %s tests found", suite)
		}
		fmt.Println(strings.Join(packages[suite], "\n"))
	}
}

// Go excludes names like Testhelper, where a lowercase letter follows the prefix.
var testName = regexp.MustCompile(`^(Test|Fuzz)([^\p{Ll}]|$)`)

// TestMain(*testing.M) is a harness. TestMain(*testing.T) is a regular test.
func harness(fn *ast.FuncDecl) bool {
	if fn.Name.Name != "TestMain" || len(fn.Type.Params.List) != 1 {
		return false
	}
	ptr, ok := fn.Type.Params.List[0].Type.(*ast.StarExpr)
	if !ok {
		return false
	}
	switch typ := ptr.X.(type) {
	case *ast.Ident:
		return typ.Name == "M"
	case *ast.SelectorExpr:
		return typ.Sel.Name == "M"
	}
	return false
}

// go list already applied platform and build constraints. Leave signature
// validation to go test, which fails on a malformed test declaration.
func (p testPackage) hasTests() bool {
	for _, name := range append(p.TestGoFiles, p.XTestGoFiles...) {
		f, err := parser.ParseFile(token.NewFileSet(), filepath.Join(p.Dir, name), nil, parser.ParseComments|parser.SkipObjectResolution)
		if err != nil {
			log.Fatal(err)
		}
		for _, decl := range f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if ok && fn.Recv == nil && testName.MatchString(fn.Name.Name) && !harness(fn) {
				return true
			}
		}
		for _, example := range doc.Examples(f) {
			if example.Output != "" || example.EmptyOutput {
				return true
			}
		}
	}
	return false
}
