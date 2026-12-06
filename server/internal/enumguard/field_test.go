package enumguard

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

const fieldAllowlistFile = "field_allowlist.json"

func (g enumGuard) checkFieldComparisons(info *types.Info, node ast.Node, report func(ast.Expr, string, string)) {
	compare := func(fieldExpr, converted ast.Expr) {
		call, ok := ast.Unparen(converted).(*ast.CallExpr)
		if !ok || len(call.Args) != 1 {
			return
		}
		target := info.Types[call.Fun]
		if !target.IsType() || !types.Identical(target.Type, types.Typ[types.String]) {
			return
		}
		enumType := info.TypeOf(call.Args[0])
		if _, ok := g.enums[namedTypeID(enumType)]; !ok {
			return
		}
		name, key := plainStringField(info, fieldExpr)
		if name == "" {
			return
		}
		enum := types.TypeString(types.Unalias(enumType), (*types.Package).Name)
		message := fmt.Sprintf("%s holds %s values as a plain string; make the field %s, or list it in enumguard/%s with the reason",
			name, enum, enum, fieldAllowlistFile)
		if key == "" {
			message += " after naming the struct"
		}
		report(converted, key, message)
	}

	switch n := node.(type) {
	case *ast.BinaryExpr:
		if n.Op == token.EQL || n.Op == token.NEQ {
			compare(n.X, n.Y)
			compare(n.Y, n.X)
		}
	case *ast.SwitchStmt:
		if n.Tag == nil {
			return
		}
		for _, stmt := range n.Body.List {
			for _, expr := range stmt.(*ast.CaseClause).List {
				compare(n.Tag, expr)
			}
		}
	}
}

func plainStringField(info *types.Info, expr ast.Expr) (name, key string) {
	selector, ok := ast.Unparen(expr).(*ast.SelectorExpr)
	if !ok {
		return "", ""
	}
	selection := info.Selections[selector]
	if selection == nil || selection.Kind() != types.FieldVal {
		return "", ""
	}
	field := selection.Obj().(*types.Var)
	if !types.Identical(field.Type(), types.Typ[types.String]) {
		return "", ""
	}

	// With promotion, the receiver may be a different struct from the one
	// declaring the field. Walk the embedding path before naming the owner.
	index := selection.Index()
	owner := indirectFieldOwner(selection.Recv())
	for _, i := range index[:len(index)-1] {
		owner = indirectFieldOwner(owner.Underlying().(*types.Struct).Field(i).Type())
	}

	pkg := field.Pkg()
	structName := "<anonymous>"
	named, isNamed := owner.(*types.Named)
	if isNamed {
		pkg = named.Obj().Pkg()
		structName = named.Obj().Name()
	}
	if pkg == nil || (pkg.Path() != serverModule && !strings.HasPrefix(pkg.Path(), serverModule+"/")) {
		return "", ""
	}
	shortPackage := strings.TrimPrefix(strings.TrimPrefix(pkg.Path(), serverModule+"/"), "internal/")
	if pkg.Path() == serverModule {
		shortPackage = pkg.Name()
	}
	name = shortPackage + "." + structName + "." + field.Name()
	if isNamed {
		key = name
	}
	return name, key
}

func indirectFieldOwner(typ types.Type) types.Type {
	if ptr, ok := typ.Underlying().(*types.Pointer); ok {
		typ = ptr.Elem()
	}
	return types.Unalias(typ)
}

var fieldPackagePath = regexp.MustCompile(`^[A-Za-z0-9_-]+(?:[./][A-Za-z0-9_-]+)*$`)

func validFieldKey(key string) bool {
	last := strings.LastIndexByte(key, '.')
	if last < 0 || !token.IsIdentifier(key[last+1:]) {
		return false
	}
	prev := strings.LastIndexByte(key[:last], '.')
	return prev >= 0 && token.IsIdentifier(key[prev+1:last]) && fieldPackagePath.MatchString(key[:prev])
}

func readFieldAllowlist(t *testing.T) map[string]string {
	t.Helper()
	data, err := os.ReadFile(fieldAllowlistFile)
	if err != nil {
		t.Fatal(err)
	}
	var allowed map[string]string
	if err := json.Unmarshal(data, &allowed); err != nil {
		t.Fatalf("%s: %v", fieldAllowlistFile, err)
	}
	if allowed == nil {
		t.Fatalf("%s: expected an object of field keys and reasons", fieldAllowlistFile)
	}
	return allowed
}

func fieldAllowlistDiagnostics(hits []finding, allowed map[string]string) []string {
	var diagnostics []string
	used := map[string]bool{}
	for _, hit := range hits {
		if hit.value != "" && strings.TrimSpace(allowed[hit.value]) != "" && validFieldKey(hit.value) {
			used[hit.value] = true
		} else {
			diagnostics = append(diagnostics, fmt.Sprintf("%s:%d:%d: %s", hit.path, hit.pos.Line, hit.pos.Column, hit.message))
		}
	}
	for _, key := range slices.Sorted(maps.Keys(allowed)) {
		switch {
		case !validFieldKey(key):
			diagnostics = append(diagnostics, fmt.Sprintf("%s: %s: field allowlist entries must use pkg.Struct.Field", fieldAllowlistFile, key))
		case strings.TrimSpace(allowed[key]) == "":
			diagnostics = append(diagnostics, fmt.Sprintf("%s: %s: field allowlist entry has no reason", fieldAllowlistFile, key))
		case !used[key]:
			diagnostics = append(diagnostics, fmt.Sprintf("%s: %s: field allowlist entry matches no permitted comparison; remove it", fieldAllowlistFile, key))
		}
	}
	return diagnostics
}

func TestFieldAllowlist(t *testing.T) {
	qualified := finding{
		path:    "internal/sample/sample.go",
		pos:     token.Position{Line: 3, Column: 7},
		rule:    plainEnumField,
		value:   "sample/nested.row.Status",
		message: "sample/nested.row.Status holds models.RunStatus values as a plain string",
	}
	anonymous := finding{
		path:    "internal/sample/sample.go",
		pos:     token.Position{Line: 4, Column: 7},
		rule:    plainEnumField,
		message: "sample.<anonymous>.Status holds models.RunStatus values as a plain string",
	}
	hits := []finding{qualified, anonymous}
	allowed := map[string]string{
		qualified.value:             "Open field with one specially handled status.",
		"sample.<anonymous>.Status": "Anonymous fields don't have stable keys.",
		"sample/old.entry.Status":   "This comparison no longer exists.",
		"sample/other.entry.Status": " ",
	}
	want := []string{
		"internal/sample/sample.go:4:7: sample.<anonymous>.Status holds models.RunStatus values as a plain string",
		"field_allowlist.json: sample.<anonymous>.Status: field allowlist entries must use pkg.Struct.Field",
		"field_allowlist.json: sample/old.entry.Status: field allowlist entry matches no permitted comparison; remove it",
		"field_allowlist.json: sample/other.entry.Status: field allowlist entry has no reason",
	}
	if got := fieldAllowlistDiagnostics(hits, allowed); !slices.Equal(got, want) {
		t.Errorf("field diagnostics %q, want %q", got, want)
	}
}
