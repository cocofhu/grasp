package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode"
)

// Code references use the declaring package so owners can reuse a local name.
func declaredCodes(t *testing.T) map[string]string {
	t.Helper()
	groups, err := declarations(os.DirFS("../.."))
	if err != nil {
		t.Fatal(err)
	}
	codes := map[string]string{}
	for _, group := range groups {
		for name, e := range group.entries {
			codes[group.pkg+"."+name] = e.Code
		}
	}
	return codes
}

func codeRef(expr ast.Expr) string {
	sel, ok := ast.Unparen(expr).(*ast.SelectorExpr)
	if !ok {
		return ""
	}
	id, ok := sel.X.(*ast.Ident)
	if !ok {
		return ""
	}
	return id.Name + "." + sel.Sel.Name
}

// The browser renders these codes from its local catalogs, so the server message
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

func TestErrorResponsesUseAppErr(t *testing.T) {
	inspectServerCalls(t, func(fset *token.FileSet, call *ast.CallExpr) {
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return
		}
		switch sel.Sel.Name {
		case "JSON", "AbortWithStatusJSON", "IndentedJSON", "PureJSON":
		default:
			return
		}
		for _, arg := range call.Args {
			body, ok := ast.Unparen(arg).(*ast.CompositeLit)
			if !ok || !isJSONResponseMap(body.Type) {
				continue
			}
			for _, element := range body.Elts {
				if kv, ok := element.(*ast.KeyValueExpr); ok {
					key := stringLiteral(kv.Key)
					if key == "code" || key == "error" {
						t.Errorf("%s: error response built by hand; return an *apperr.Error through writeError / writeErrorStatus (handlers) or writeAuthError (auth)", fset.Position(body.Pos()))
						break
					}
				}
			}
		}
	})
}

func isJSONResponseMap(expr ast.Expr) bool {
	if selector(expr, "gin") == "H" {
		return true
	}
	m, ok := expr.(*ast.MapType)
	if !ok || !isIdent(m.Key, "string") {
		return false
	}
	if isIdent(m.Value, "any") {
		return true
	}
	i, ok := m.Value.(*ast.InterfaceType)
	return ok && len(i.Methods.List) == 0
}

func TestErrorTextIsNotACode(t *testing.T) {
	looksLikeCode := regexp.MustCompile(`^[a-z]+(_[a-z0-9]+)+$`)
	inspectServerCalls(t, func(fset *token.FileSet, call *ast.CallExpr) {
		if len(call.Args) == 0 || (selector(call.Fun, "errors") != "New" && selector(call.Fun, "fmt") != "Errorf") {
			return
		}
		if message := stringLiteral(call.Args[0]); looksLikeCode.MatchString(message) {
			t.Errorf("%s: error text %q looks like an API code; declare the code in its owner’s errors.yaml and give the error an English sentence", fset.Position(call.Args[0].Pos()), message)
		}
	})
}

// statusExceptions are codes returned with more than one HTTP status. Each
// entry predates this test; give a new one a reason, or use one status.
var statusExceptions = map[string]string{
	"agentcodes.AgentNotFound":              "An unknown agent selected in a request is a 400. Looking up the agent resource itself returns 404.",
	"identitycodes.EmbedTicketInvalid":      "pre-existing: 401 and 404; review",
	"agentcodes.ModelCatalogUnavailable":    "pre-existing: 503 and in-band 200",
	"agentcodes.OpenCodeCatalogUnavailable": "pre-existing: 503 and in-band 200",
	"agentcodes.SharedAgentUnavailable":     "pre-existing: 404 and 500; review",
}

func TestCodeKeepsOneStatus(t *testing.T) {
	statuses := map[string]map[string]struct{}{}
	codes := declaredCodes(t)
	inspectServerCalls(t, func(_ *token.FileSet, call *ast.CallExpr) {
		var codeIndex int
		switch selector(call.Fun, "apperr") {
		case "New":
			codeIndex = 1
		case "Wrap":
			codeIndex = 2
		default:
			return
		}
		if len(call.Args) <= codeIndex {
			return
		}
		code := codeRef(call.Args[codeIndex])
		status := selector(call.Args[codeIndex-1], "http")
		if _, declared := codes[code]; !declared || !strings.HasPrefix(status, "Status") {
			return
		}
		if statuses[code] == nil {
			statuses[code] = map[string]struct{}{}
		}
		statuses[code][status] = struct{}{}
	})
	for _, code := range slices.Sorted(maps.Keys(statuses)) {
		if len(statuses[code]) > 1 && statusExceptions[code] == "" {
			t.Errorf("%s is returned with statuses %v; use one status, or add it to statusExceptions with the reason", code, slices.Sorted(maps.Keys(statuses[code])))
		}
	}
	for _, code := range slices.Sorted(maps.Keys(statusExceptions)) {
		if len(statuses[code]) < 2 {
			t.Errorf("%s is returned with statuses %v; remove it from statusExceptions", code, slices.Sorted(maps.Keys(statuses[code])))
		}
	}
}

// inspectServerCalls visits non-test Go calls in the server and built-in plugins.
func inspectServerCalls(t *testing.T, visit func(fset *token.FileSet, call *ast.CallExpr)) {
	t.Helper()
	root := filepath.Join("..", "..")
	roots := []string{}
	for _, dir := range []string{"cmd", "internal", "plugins", "kernel", "server"} {
		roots = append(roots, filepath.Join(root, dir))
	}
	fset := token.NewFileSet()
	scan := func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		file, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		normalizeCodeImports(file)
		ast.Inspect(file, func(n ast.Node) bool {
			if call, ok := n.(*ast.CallExpr); ok {
				visit(fset, call)
			}
			return true
		})
		return nil
	}
	for _, dir := range roots {
		if err := filepath.WalkDir(dir, scan); err != nil {
			t.Fatal(err)
		}
	}
}

// Normalize explicit import aliases before checking constructors and constants.
func normalizeCodeImports(file *ast.File) {
	aliases := map[string]string{}
	for _, imp := range file.Imports {
		if imp.Name == nil {
			continue
		}
		p := stringLiteral(imp.Path)
		if p == module+kernelDir {
			aliases[imp.Name.Name] = "apperr"
		} else if dir, ok := strings.CutSuffix(p, "/api/errcodes"); ok && strings.HasPrefix(dir, module+"plugins/") {
			aliases[imp.Name.Name] = strings.ReplaceAll(filepath.Base(dir), "-", "") + "codes"
		}
	}
	if len(aliases) == 0 {
		return
	}
	ast.Inspect(file, func(n ast.Node) bool {
		if sel, ok := n.(*ast.SelectorExpr); ok {
			if id, ok := sel.X.(*ast.Ident); ok && aliases[id.Name] != "" {
				id.Name = aliases[id.Name]
			}
		}
		return true
	})
}

func isCodeRef(expr ast.Expr, codes map[string]string) bool {
	_, declared := codes[codeRef(expr)]
	return declared
}

func selector(expr ast.Expr, pkg string) string {
	if sel, ok := ast.Unparen(expr).(*ast.SelectorExpr); ok && isIdent(sel.X, pkg) {
		return sel.Sel.Name
	}
	return ""
}

func isIdent(expr ast.Expr, name string) bool {
	id, ok := expr.(*ast.Ident)
	return ok && id.Name == name
}

func stringLiteral(expr ast.Expr) string {
	if lit, ok := ast.Unparen(expr).(*ast.BasicLit); ok && lit.Kind == token.STRING {
		value, _ := strconv.Unquote(lit.Value)
		return value
	}
	return ""
}

func isHan(r rune) bool { return unicode.Is(unicode.Han, r) }
