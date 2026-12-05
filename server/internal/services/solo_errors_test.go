package services

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strings"
	"testing"
	"unicode"
)

// Coded Solo errors are translated in web/src/locales by their apperr code,
// so call sites name a catalog constant and keep the server message English.
func TestSoloErrorsUseCatalogCodes(t *testing.T) {
	type args struct{ code, msg int }
	constructors := map[string]args{"soloErr": {1, 2}, "soloErrParams": {1, 2}, "soloWrap": {2, 3}}
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.CompositeLit:
				if ident, ok := n.Type.(*ast.Ident); ok && ident.Name == "SoloError" {
					t.Errorf("%s: build SoloError with soloErr, soloErrParams or soloWrap", fset.Position(n.Pos()))
				}
			case *ast.CallExpr:
				fn, ok := n.Fun.(*ast.Ident)
				if !ok {
					return true
				}
				at, ok := constructors[fn.Name]
				if !ok || len(n.Args) <= at.msg {
					return true
				}
				if lit, ok := n.Args[at.code].(*ast.BasicLit); ok {
					t.Errorf("%s: use an apperr constant instead of code %s", fset.Position(lit.Pos()), lit.Value)
				}
				if lit, ok := n.Args[at.msg].(*ast.BasicLit); ok && strings.ContainsFunc(lit.Value, isHan) {
					t.Errorf("%s: Chinese fallback %s", fset.Position(lit.Pos()), lit.Value)
				}
			}
			return true
		})
	}
}

func isHan(r rune) bool { return unicode.Is(unicode.Han, r) }
