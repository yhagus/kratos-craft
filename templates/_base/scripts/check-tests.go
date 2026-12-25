//go:build ignore

// Command check-tests rejects tautological tests: assertions that pass or
// fail whatever the code under test does, such as comparing a value with
// itself. It reads Go test files, and any Go file in a tests directory, below
// the directories given as arguments.
//
// It reports only what the source alone proves. It ignores comparisons of two
// calls, which can test uniqueness or determinism, and conditions on named
// constants, which can vary by platform. Whether an expected value is
// independent of the implementation is left to review.
package main

import (
	"bytes"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// comparisons names the functions that compare their first two arguments.
var comparisons = []string{
	"bytes.Compare",
	"bytes.Equal",
	"bytes.EqualFold",
	"cmp.Compare",
	"errors.Is",
	"maps.Equal",
	"reflect.DeepEqual",
	"slices.Compare",
	"slices.Equal",
	"strings.Compare",
	"strings.EqualFold",
	"github.com/google/go-cmp/cmp.Diff",
	"github.com/google/go-cmp/cmp.Equal",
}

// testifyComparisons and testifyConditions name the testify assertions that
// take, after t, two values to compare or one condition. Each also has a
// variant ending in f.
var (
	testifyPackages    = []string{"github.com/stretchr/testify/assert", "github.com/stretchr/testify/require"}
	testifyComparisons = []string{"Equal", "EqualValues", "Exactly", "NotEqual", "NotEqualValues", "NotSame", "Same"}
	testifyConditions  = []string{"False", "True"}
)

// pureCalls names the builtin functions and conversions that always return
// the same result for the same argument.
var pureCalls = []string{
	"bool", "byte", "cap", "float32", "float64", "int", "int16", "int32", "int64", "int8",
	"len", "rune", "string", "uint", "uint16", "uint32", "uint64", "uint8", "uintptr",
}

func main() {
	findings, err := check(os.Args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, "check-tests:", err)
		os.Exit(2)
	}
	if len(findings) > 0 {
		fmt.Println("Tests that cannot detect a regression:")
		for _, finding := range findings {
			fmt.Println(finding)
		}
		fmt.Println("Compare against an expected value chosen independently of the code under test.")
		os.Exit(1)
	}
}

// check returns the findings in every test file below roots. Finding no test
// file is an error, since a mistyped directory would otherwise pass.
func check(roots []string) ([]string, error) {
	var findings []string
	files := 0
	for _, root := range roots {
		err := filepath.WalkDir(root, func(name string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() {
				if name != root && skippedDir(entry.Name()) {
					return filepath.SkipDir
				}
				return nil
			}
			if !isTestSource(name) {
				return nil
			}
			files++
			found, err := checkFile(name)
			findings = append(findings, found...)
			return err
		})
		if err != nil {
			return nil, err
		}
	}
	if files == 0 {
		return nil, errors.New("no Go test files found")
	}
	return findings, nil
}

// skippedDir reports whether a directory holds caches or dependencies.
func skippedDir(name string) bool {
	return strings.HasPrefix(name, ".") || name == "node_modules" || name == "vendor"
}

func isTestSource(name string) bool {
	if strings.HasSuffix(name, "_test.go") {
		return true
	}
	dirs := strings.Split(filepath.ToSlash(filepath.Dir(name)), "/")
	return strings.HasSuffix(name, ".go") && slices.Contains(dirs, "tests")
}

func checkFile(name string) ([]string, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, name, nil, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	imports := importedPackages(file)
	var findings []string
	report := func(node ast.Node, format string, args ...any) {
		findings = append(findings, fmt.Sprintf("%s: %s", fset.Position(node.Pos()), fmt.Sprintf(format, args...)))
	}
	ast.Inspect(file, func(node ast.Node) bool {
		switch node := node.(type) {
		case *ast.BinaryExpr:
			if isComparison(node.Op) && sameValue(node.X, node.Y) {
				hint := ""
				if node.Op == token.EQL || node.Op == token.NEQ {
					hint = " (use math.IsNaN to detect NaN)"
				}
				report(node, "%s is compared with itself%s", source(node.X), hint)
			}
			if impossibleLength(node) {
				report(node, "%s never depends on the length", source(node))
			}
		case *ast.IfStmt:
			if value, constant := constantCondition(node.Cond); constant {
				report(node.Cond, "the condition %s is always %t", source(node.Cond), value)
			}
		case *ast.CallExpr:
			function := qualifiedName(node.Fun, imports)
			if x, y, ok := comparedArguments(function, node.Args); ok && sameValue(x, y) {
				report(node, "%s compares %s with itself", source(node.Fun), source(x))
			}
			if isTestify(function, testifyConditions) && len(node.Args) >= 2 {
				if value, constant := constantCondition(node.Args[1]); constant {
					report(node, "%s checks a condition that is always %t", source(node.Fun), value)
				}
			}
		}
		return true
	})
	return findings, nil
}

// importedPackages maps the names a file uses for its imports to their paths.
func importedPackages(file *ast.File) map[string]string {
	imports := map[string]string{}
	for _, spec := range file.Imports {
		importPath, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			continue // The parser accepts only quoted paths.
		}
		name := path.Base(importPath)
		if spec.Name != nil {
			name = spec.Name.Name
		}
		imports[name] = importPath
	}
	return imports
}

// qualifiedName returns the import path and name of a called package
// function, or "" for any other call.
func qualifiedName(fun ast.Expr, imports map[string]string) string {
	selector, ok := fun.(*ast.SelectorExpr)
	if !ok {
		return ""
	}
	pkg, ok := selector.X.(*ast.Ident)
	if !ok || imports[pkg.Name] == "" {
		return ""
	}
	return imports[pkg.Name] + "." + selector.Sel.Name
}

// comparedArguments returns the two arguments that a call to function
// compares, and false when it is not a known comparison.
func comparedArguments(function string, args []ast.Expr) (x, y ast.Expr, ok bool) {
	if isTestify(function, testifyComparisons) && len(args) > 0 {
		args = args[1:] // t
	} else if !slices.Contains(comparisons, function) {
		return nil, nil, false
	}
	if len(args) < 2 {
		return nil, nil, false
	}
	return args[0], args[1], true
}

func isTestify(function string, assertions []string) bool {
	for _, pkg := range testifyPackages {
		if name, ok := strings.CutPrefix(function, pkg+"."); ok {
			return slices.Contains(assertions, name) || slices.Contains(assertions, strings.TrimSuffix(name, "f"))
		}
	}
	return false
}

func isComparison(op token.Token) bool {
	switch op {
	case token.EQL, token.NEQ, token.LSS, token.LEQ, token.GTR, token.GEQ:
		return true
	}
	return false
}

// sameValue reports whether x and y are the same expression and evaluating it
// twice gives the same value.
func sameValue(x, y ast.Expr) bool {
	return isPure(x) && source(x) == source(y)
}

func isPure(expr ast.Expr) bool {
	switch expr := expr.(type) {
	case *ast.Ident, *ast.BasicLit:
		return true
	case *ast.ParenExpr:
		return isPure(expr.X)
	case *ast.SelectorExpr:
		return isPure(expr.X)
	case *ast.StarExpr:
		return isPure(expr.X)
	case *ast.IndexExpr:
		return isPure(expr.X) && isPure(expr.Index)
	case *ast.UnaryExpr:
		return expr.Op != token.ARROW && isPure(expr.X)
	case *ast.BinaryExpr:
		return isPure(expr.X) && isPure(expr.Y)
	case *ast.CallExpr:
		name, ok := expr.Fun.(*ast.Ident)
		return ok && slices.Contains(pureCalls, name.Name) && len(expr.Args) == 1 && isPure(expr.Args[0])
	}
	return false
}

// impossibleLength reports whether a comparison with zero ignores the length
// it checks: len(x) < 0 is always false and len(x) >= 0 always true.
func impossibleLength(expr *ast.BinaryExpr) bool {
	if expr.Op != token.LSS && expr.Op != token.GEQ {
		return false
	}
	call, ok := expr.X.(*ast.CallExpr)
	if !ok {
		return false
	}
	name, ok := call.Fun.(*ast.Ident)
	zero, isLiteral := expr.Y.(*ast.BasicLit)
	return ok && name.Name == "len" && isLiteral && zero.Value == "0"
}

// constantCondition evaluates a condition that true and false literals decide
// alone, such as x || true.
func constantCondition(expr ast.Expr) (value, constant bool) {
	switch expr := expr.(type) {
	case *ast.Ident:
		return expr.Name == "true", expr.Name == "true" || expr.Name == "false"
	case *ast.ParenExpr:
		return constantCondition(expr.X)
	case *ast.UnaryExpr:
		value, constant := constantCondition(expr.X)
		return !value, constant && expr.Op == token.NOT
	case *ast.BinaryExpr:
		if expr.Op != token.LAND && expr.Op != token.LOR {
			return false, false
		}
		x, xConstant := constantCondition(expr.X)
		y, yConstant := constantCondition(expr.Y)
		decisive := expr.Op == token.LOR // true decides ||, false decides &&
		if (xConstant && x == decisive) || (yConstant && y == decisive) {
			return decisive, true
		}
		return !decisive, xConstant && yConstant
	}
	return false, false
}

// source returns an expression as gofmt writes it, without outer parentheses.
func source(expr ast.Expr) string {
	var out bytes.Buffer
	if err := printer.Fprint(&out, token.NewFileSet(), ast.Unparen(expr)); err != nil {
		panic(err) // A parsed expression always prints to a buffer.
	}
	return out.String()
}
