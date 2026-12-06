package handlers

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// Check the composite literal, including multiline literals and bodies assigned
// before c.JSON. Key order and the choice of Gin response method do not matter.
func TestHandlerErrorsHaveCodes(t *testing.T) {
	// These responses are consumed exclusively by the gateway and sandbox MCP transport.
	internal := map[string]string{
		"health.go/SandboxInject/inject store unavailable": "one-shot gateway config bundle download",
		"health.go/MCPRPC/unauthorized":                    "sandbox JSON-RPC transport authentication",
	}
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fileset := token.NewFileSet()
	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fileset, path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok {
				continue
			}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				lit, ok := n.(*ast.CompositeLit)
				if !ok {
					return true
				}
				sel, ok := lit.Type.(*ast.SelectorExpr)
				if !ok || sel.Sel.Name != "H" {
					return true
				}
				var failure ast.Expr
				for _, elt := range lit.Elts {
					kv, ok := elt.(*ast.KeyValueExpr)
					if !ok {
						continue
					}
					switch stringLiteral(kv.Key) {
					case "code":
						return true
					case "error":
						failure = kv.Value
					}
				}
				if failure != nil {
					key := path + "/" + fn.Name.Name + "/" + stringLiteral(failure)
					if _, allowed := internal[key]; allowed {
						delete(internal, key)
					} else {
						t.Errorf("%s: use a registered API error code", fileset.Position(lit.Pos()))
					}
				}
				return true
			})
		}
	}
	for key, reason := range internal {
		t.Errorf("remove stale exception %s (%s)", key, reason)
	}
}

func stringLiteral(expr ast.Expr) string {
	lit, ok := expr.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return ""
	}
	s, _ := strconv.Unquote(lit.Value)
	return s
}
