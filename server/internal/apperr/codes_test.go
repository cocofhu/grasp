package apperr

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode"
)

// declaredCodes maps each code constant in codes.go to its value.
func declaredCodes(t *testing.T) map[string]string {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), "codes.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	declared := map[string]string{}
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.CONST {
			continue
		}
		for _, spec := range gen.Specs {
			value := spec.(*ast.ValueSpec)
			typ, ok := value.Type.(*ast.Ident)
			if !ok || typ.Name != "Code" || len(value.Values) != len(value.Names) {
				t.Fatalf("%s must explicitly declare Code constants with values", value.Names[0])
			}
			for i, name := range value.Names {
				lit, ok := value.Values[i].(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					t.Fatalf("%s must have a string literal value", name)
				}
				code, err := strconv.Unquote(lit.Value)
				if err != nil {
					t.Fatal(err)
				}
				declared[name.Name] = code
			}
		}
	}
	return declared
}

func TestCodesListsEveryDeclaredCode(t *testing.T) {
	declared := slices.Sorted(maps.Values(declaredCodes(t)))
	listed := Codes()
	slices.Sort(listed)
	if len(declared) == 0 || !slices.Equal(declared, listed) {
		t.Fatalf("declared codes %v, Codes() %v", declared, listed)
	}
}

// The browser renders these codes from web/src/locales, so the server message
// is only a fallback for logs and old clients and must not duplicate the copy.
func TestTranslatedCodesUseEnglishFallbacks(t *testing.T) {
	codes := declaredCodes(t)
	inspectServerCalls(t, func(fset *token.FileSet, call *ast.CallExpr) {
		if !slices.ContainsFunc(call.Args, func(arg ast.Expr) bool { return isCodeRef(arg, codes) }) {
			return
		}
		for _, arg := range call.Args {
			ast.Inspect(arg, func(n ast.Node) bool {
				if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING && strings.ContainsFunc(lit.Value, isHan) {
					t.Errorf("%s: translated code with Chinese fallback %s", fset.Position(lit.Pos()), lit.Value)
				}
				return true
			})
		}
	})
}

func TestErrorsUseDeclaredCodes(t *testing.T) {
	inspectServerCalls(t, func(fset *token.FileSet, call *ast.CallExpr) {
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || len(call.Args) < 3 {
			return
		}
		pkg, ok := sel.X.(*ast.Ident)
		if !ok || pkg.Name != "apperr" || (sel.Sel.Name != "New" && sel.Sel.Name != "Wrap") {
			return
		}
		code := call.Args[1]
		if sel.Sel.Name == "Wrap" {
			code = call.Args[2]
		}
		if lit, ok := code.(*ast.BasicLit); ok {
			t.Errorf("%s: declare code %s in codes.go", fset.Position(lit.Pos()), lit.Value)
		}
	})
}

// inspectServerCalls visits every call in the server module's non-test sources.
func inspectServerCalls(t *testing.T, visit func(fset *token.FileSet, call *ast.CallExpr)) {
	t.Helper()
	fset := token.NewFileSet()
	err := filepath.WalkDir(filepath.Join("..", ".."), func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		ast.Inspect(file, func(n ast.Node) bool {
			if call, ok := n.(*ast.CallExpr); ok {
				visit(fset, call)
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func isCodeRef(expr ast.Expr, codes map[string]string) bool {
	sel, ok := expr.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	_, declared := codes[sel.Sel.Name]
	return ok && pkg.Name == "apperr" && declared
}

func isHan(r rune) bool { return unicode.Is(unicode.Han, r) }
