package session

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strings"
	"testing"
	"unicode"
)

// Coded Conversation errors are translated in web/src/locales by their apperr code,
// so call sites name a catalog constant and keep the server message English.
func TestConversationErrorsUseCatalogCodes(t *testing.T) {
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
		ast.Inspect(file, checkConversationErrors(t, fset))
	}
}

func isHan(r rune) bool { return unicode.Is(unicode.Han, r) }

func checkConversationErrors(t *testing.T, fset *token.FileSet) func(ast.Node) bool {
	type args struct{ code, msg int }
	constructors := map[string]args{"conversationErr": {1, 2}, "conversationErrParams": {1, 2}, "conversationWrap": {2, 3}}
	return func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.CompositeLit:
			if ident, ok := n.Type.(*ast.Ident); ok && ident.Name == "ConversationError" {
				t.Errorf("%s: build ConversationError with conversationErr, conversationErrParams or conversationWrap", fset.Position(n.Pos()))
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
	}
}
