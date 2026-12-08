package apperr

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode"

	"github.com/cocofhu/grasp/internal/buildmanifest"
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
			t.Errorf("%s: error text %q looks like an API code; declare the code in apperr and give the error an English sentence", fset.Position(call.Args[0].Pos()), message)
		}
	})
}

// statusExceptions are codes returned with more than one HTTP status. Each
// entry predates this test; give a new one a reason, or use one status.
var statusExceptions = map[string]string{
	"AgentNotFound":              "pre-existing: 400 and 404; review",
	"AlreadyDone":                "pre-existing: 400 and in-band 200",
	"EmbedTicketInvalid":         "pre-existing: 401 and 404; review",
	"GateNotPending":             "pre-existing: 400 and 404; review",
	"ModelCatalogUnavailable":    "pre-existing: 503 and in-band 200",
	"NodeNotFound":               "pre-existing: 400 and 404; review",
	"OpenCodeCatalogUnavailable": "pre-existing: 503 and in-band 200",
	"PreviewSandboxGone":         "pre-existing: 404 and 410; review",
	"ReviewBusy":                 "pre-existing: 409 and in-band 200",
	"ReviewSessionUnavailable":   "pre-existing: 400 and 409; review",
	"ReviewValidationFailed":     "pre-existing: 409 and in-band 200",
	"RunEnded":                   "pre-existing: 400 and 409; review",
	"ShareLinkInactive":          "pre-existing: 403 and 410; review",
	"SharedAgentUnavailable":     "pre-existing: 404 and 500; review",
	"WorkspaceUnavailable":       "pre-existing: 409 and 500; review",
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
		code := selector(call.Args[codeIndex], "apperr")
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
	repository := filepath.Join(root, "..")
	dirs, err := buildmanifest.ServerPluginDirs(repository)
	if err != nil {
		t.Fatal(err)
	}
	roots := []string{root}
	for _, dir := range dirs {
		roots = append(roots, filepath.Join(repository, dir))
	}
	fset := token.NewFileSet()
	scan := func(path string, d fs.DirEntry, err error) error {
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
	}
	for _, dir := range roots {
		if err := filepath.WalkDir(dir, scan); err != nil {
			t.Fatal(err)
		}
	}
}

func isCodeRef(expr ast.Expr, codes map[string]string) bool {
	_, declared := codes[selector(expr, "apperr")]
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
