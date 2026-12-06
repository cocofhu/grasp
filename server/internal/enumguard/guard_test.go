// Package enumguard checks uses of the workflow enums outside test fixtures.
package enumguard

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/tools/go/packages"
)

const (
	serverModule = "github.com/cocofhu/grasp"
	modelsPath   = serverModule + "/internal/models"
	nodeTypeID   = modelsPath + ".NodeType"
)

// guarded lists the enums whose constant values must use the declarations in models.
var guarded = []string{
	modelsPath + ".RunStatus",
	modelsPath + ".NodeRunStatus",
	modelsPath + ".NodeState",
	nodeTypeID,
}

type rule int

const (
	typedConstant rule = iota
	plainBinding
	sqlLiteral
)

type finding struct {
	pos     token.Position
	path    string
	decl    string
	rule    rule
	value   string
	message string
}

func TestNoEnumLiterals(t *testing.T) {
	root := serverRoot(t)
	pkgs := load(t, root, "./...")
	guard := newGuard(t, pkgs)
	data, err := os.ReadFile("allowlist.json")
	if err != nil {
		t.Fatal(err)
	}
	var allowed map[string]string
	if err := json.Unmarshal(data, &allowed); err != nil {
		t.Fatal(err)
	}
	used := map[string]bool{}
	for _, pkg := range pkgs {
		for _, hit := range guard.check(t, root, pkg) {
			switch {
			case hit.canAllow() && strings.TrimSpace(allowed[hit.decl]) != "":
				used[hit.decl] = true
			case hit.rule == plainBinding && strings.TrimSpace(allowed[hit.path]) != "":
				used[hit.path] = true
			default:
				t.Errorf("%s:%d:%d: %s", hit.path, hit.pos.Line, hit.pos.Column, hit.message)
			}
		}
	}
	for key, reason := range allowed {
		if strings.TrimSpace(reason) == "" {
			t.Errorf("%s: allowlist entry has no reason", key)
		}
		if !used[key] {
			t.Errorf("%s: allowlist entry matches no permitted literal; remove it", key)
		}
	}
}

func (f finding) canAllow() bool {
	return f.rule == plainBinding ||
		(f.rule == typedConstant && f.decl == "internal/engine/dialogue_state.go#Engine.buildObserved" && f.value == "interrupted")
}

func TestGuardSample(t *testing.T) {
	root := serverRoot(t)
	const fixture = "./internal/enumguard/testdata/sample"
	pkgs := load(t, root, "./internal/models", fixture)
	guard := newGuard(t, pkgs)
	for _, pkg := range pkgs {
		if pkg.PkgPath != serverModule+strings.TrimPrefix(fixture, ".") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(root, fixture, "sample.go"))
		if err != nil {
			t.Fatal(err)
		}
		var want, got []int
		for i, line := range strings.Split(string(data), "\n") {
			if strings.HasSuffix(line, "// want") {
				want = append(want, i+1)
			}
		}
		for _, hit := range guard.check(t, root, pkg) {
			got = append(got, hit.pos.Line)
			t.Logf("%d: %s", hit.pos.Line, hit.message)
		}
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("flagged lines %v, want %v", got, want)
		}
		return
	}
	t.Fatal("fixture package was not loaded")
}

func serverRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func load(t *testing.T, root string, patterns ...string) []*packages.Package {
	t.Helper()
	pkgs, err := packages.Load(&packages.Config{
		Mode: packages.NeedName | packages.NeedFiles | packages.NeedSyntax |
			packages.NeedTypes | packages.NeedTypesInfo,
		Dir: root,
	}, patterns...)
	if err != nil {
		t.Fatal(err)
	}
	if packages.PrintErrors(pkgs) > 0 {
		t.Fatal("could not load packages for enumguard")
	}
	return pkgs
}

type enumGuard struct {
	enums   map[string]map[string]string // enum type, value, constant name
	columns map[string]map[string]bool   // SQL column or map key, known values
}

func newGuard(t *testing.T, pkgs []*packages.Package) enumGuard {
	t.Helper()
	enums := make(map[string]map[string]string, len(guarded))
	for _, name := range guarded {
		enums[name] = map[string]string{}
	}
	columns := map[string]map[string]bool{"status": {}, "node_type": {}}
	for _, pkg := range pkgs {
		if pkg.PkgPath != modelsPath {
			continue
		}
		scope := pkg.Types.Scope()
		for _, name := range scope.Names() {
			c, ok := scope.Lookup(name).(*types.Const)
			if !ok || c.Val().Kind() != constant.String {
				continue
			}
			typeID := namedTypeID(c.Type())
			values, ok := enums[typeID]
			if !ok {
				continue
			}
			value := constant.StringVal(c.Val())
			values[value] = name
			if value == "" {
				continue // the zero value is not a persisted status
			}
			column := "status"
			if typeID == nodeTypeID {
				column = "node_type"
			}
			columns[column][value] = true
		}
	}
	for name, values := range enums {
		if len(values) == 0 {
			t.Fatalf("no constants found for %s", name)
		}
	}
	return enumGuard{enums: enums, columns: columns}
}

func (g enumGuard) check(t *testing.T, root string, pkg *packages.Package) []finding {
	t.Helper()
	var out []finding
	info := pkg.TypesInfo
	bindings := checkBindings(pkg.PkgPath)
	for _, file := range pkg.Syntax {
		path, err := filepath.Rel(root, pkg.Fset.Position(file.Pos()).Filename)
		if err != nil {
			t.Fatal(err)
		}
		path = filepath.ToSlash(path)
		for _, decl := range file.Decls {
			for _, d := range declarations(decl) {
				key := path + "#" + d.name
				report := func(r rule, n ast.Node, value, message string) {
					out = append(out, finding{pkg.Fset.Position(n.Pos()), path, key, r, value, message})
				}
				defineEnum := path == "internal/models/enums.go" && isConstSpec(info, d.node)
				ast.Inspect(d.node, func(n ast.Node) bool {
					if expr, ok := n.(ast.Expr); ok && !defineEnum {
						enum, value, bad := g.enumExpression(info, expr)
						if bad {
							report(typedConstant, expr, value, g.typeMessage(pkg.PkgPath, enum, value))
							return false // a folded expression needs only one diagnostic
						}
					}
					if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING {
						value, _ := strconv.Unquote(lit.Value)
						if hardCodedStatus.MatchString(value) {
							report(sqlLiteral, lit, value, "status hard-coded in SQL text; bind it as a query argument")
						}
					}
					if bindings {
						g.checkBindings(info, n, func(expr ast.Expr, column, value string) {
							message := fmt.Sprintf("%q used for %s as a plain string. Use the matching models constant. "+
								"For a value from another domain, document the exception under %q in enumguard/allowlist.json", value, column, key)
							report(plainBinding, expr, value, message)
						})
					}
					return true
				})
			}
		}
	}
	return out
}

func isConstSpec(info *types.Info, n ast.Node) bool {
	spec, ok := n.(*ast.ValueSpec)
	if !ok {
		return false
	}
	_, ok = info.Defs[spec.Names[0]].(*types.Const)
	return ok
}

func (g enumGuard) enumExpression(info *types.Info, expr ast.Expr) (enum, value string, bad bool) {
	if expr != ast.Unparen(expr) {
		return "", "", false
	}
	tv := info.Types[expr]
	enum = namedTypeID(tv.Type)
	if g.enums[enum] == nil || tv.Value == nil || tv.Value.Kind() != constant.String {
		return "", "", false
	}
	// go/types gives an untyped alias the enum type at the use site. Check the
	// original object's type to distinguish it from an actual enum constant.
	var obj types.Object
	switch expr := expr.(type) {
	case *ast.Ident:
		obj = info.Uses[expr]
	case *ast.SelectorExpr:
		obj = info.Uses[expr.Sel]
	}
	if c, ok := obj.(*types.Const); ok && namedTypeID(c.Type()) == enum {
		return "", "", false
	}
	return enum, constant.StringVal(tv.Value), true
}

func (g enumGuard) typeMessage(pkgPath, enum, value string) string {
	displayType := strings.TrimPrefix(enum, modelsPath+".")
	prefix := ""
	if pkgPath != modelsPath {
		prefix = "models."
	}
	if name := g.enums[enum][value]; name != "" {
		return fmt.Sprintf("%q used as %s%s; write %s%s", value, prefix, displayType, prefix, name)
	}
	return fmt.Sprintf("%q used as %s%s; use one of its declared constants", value, prefix, displayType)
}

func namedTypeID(t types.Type) string {
	named, ok := types.Unalias(t).(*types.Named)
	if !ok || named.Obj().Pkg() == nil {
		return ""
	}
	return named.Obj().Pkg().Path() + "." + named.Obj().Name()
}

func checkBindings(path string) bool {
	switch strings.TrimPrefix(path, serverModule+"/internal/") {
	case "engine", "services", "gateshare", "handlers", "models", "nodereg":
		return true
	}
	return path == serverModule+"/internal/enumguard/testdata/sample"
}

const enumSQLColumn = "(\"(?:status|node_type)\"|\x60(?:status|node_type)\x60|\\b(?:status|node_type)\\b)"
const statusSQLOperator = "(?:=|<>|!=|\\b(?:not\\s+)?in\\b)"

var (
	sqlToken        = regexp.MustCompile("'(?:[^']|'')*'|\"(?:[^\"]|\"\")*\"|\x60[^\x60]*\x60|\\?")
	bindingColumn   = regexp.MustCompile("(?i)" + enumSQLColumn + "\\s*" + statusSQLOperator + "\\s*(?:\\(\\s*(?:\\?\\s*,\\s*)*)?$")
	hardCodedStatus = regexp.MustCompile("(?i)(?:\"status\"|\x60status\x60|\\bstatus\\b)\\s*" + statusSQLOperator + "\\s*\\(?\\s*'(?:[^']|'')*'")
)

// Map checks inspect composite literals. Index assignments are outside this check.
func (g enumGuard) checkBindings(info *types.Info, node ast.Node, report func(ast.Expr, string, string)) {
	switch n := node.(type) {
	case *ast.CompositeLit:
		if !isStringAnyMap(info.TypeOf(n)) {
			return
		}
		for _, el := range n.Elts {
			if kv, ok := el.(*ast.KeyValueExpr); ok {
				g.checkBindingValue(info, kv.Value, stringConstant(info, kv.Key), report)
			}
		}
	case *ast.CallExpr:
		name, args := gormCall(info, n)
		switch name {
		case "Update", "UpdateColumn":
			if len(args) >= 2 {
				g.checkBindingValue(info, args[1], stringConstant(info, args[0]), report)
			}
		case "Where", "Not", "Or", "Having", "Joins", "InnerJoins", "Select", "Raw", "Exec", "Table":
			g.checkSQLArgs(info, args, report)
		case "First", "Last", "Take", "Find", "Delete", "FirstOrInit", "FirstOrCreate":
			g.checkSQLArgs(info, args[1:], report)
		}
	}
}

func gormCall(info *types.Info, call *ast.CallExpr) (string, []ast.Expr) {
	fun, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
	if !ok {
		return "", nil
	}
	sel := info.Selections[fun]
	if sel == nil {
		return "", nil
	}
	method, ok := sel.Obj().(*types.Func)
	if !ok {
		return "", nil
	}
	recv, ok := method.Type().(*types.Signature).Recv().Type().(*types.Pointer)
	if !ok || namedTypeID(recv.Elem()) != "gorm.io/gorm.DB" {
		return "", nil
	}
	args := call.Args
	if sel.Kind() == types.MethodExpr {
		args = args[1:] // a method expression takes the receiver as its first argument
	}
	return fun.Sel.Name, args
}

func (g enumGuard) checkSQLArgs(info *types.Info, args []ast.Expr, report func(ast.Expr, string, string)) {
	if len(args) < 2 {
		return
	}
	query := stringConstant(info, args[0])
	arg := 1
	for _, match := range sqlToken.FindAllStringIndex(query, -1) {
		if query[match[0]] != '?' {
			continue // a question mark inside a SQL quote is not a binding
		}
		if col := bindingColumn.FindStringSubmatch(query[:match[0]]); col != nil {
			key := strings.ToLower(strings.Trim(col[1], "\"\x60"))
			g.checkBindingValue(info, args[arg], key, report)
		}
		arg++
		if arg == len(args) {
			break
		}
	}
}

func (g enumGuard) checkBindingValue(info *types.Info, expr ast.Expr, key string, report func(ast.Expr, string, string)) {
	values := g.columns[key]
	if values == nil {
		return
	}
	expr = ast.Unparen(expr)
	if lit, ok := expr.(*ast.CompositeLit); ok {
		switch info.TypeOf(lit).Underlying().(type) {
		case *types.Slice, *types.Array:
			for _, el := range lit.Elts {
				if kv, ok := el.(*ast.KeyValueExpr); ok {
					el = kv.Value
				}
				g.checkBindingValue(info, el, key, report)
			}
		}
		return
	}
	lit, ok := expr.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING || !types.Identical(info.TypeOf(lit), types.Typ[types.String]) {
		return
	}
	if value := stringConstant(info, lit); values[value] {
		report(lit, key, value)
	}
}

func isStringAnyMap(t types.Type) bool {
	m, ok := t.Underlying().(*types.Map)
	return ok && types.Identical(m.Key(), types.Typ[types.String]) &&
		types.Identical(m.Elem(), types.Universe.Lookup("any").Type())
}

func stringConstant(info *types.Info, expr ast.Expr) string {
	if tv := info.Types[expr]; tv.Value != nil && tv.Value.Kind() == constant.String {
		return constant.StringVal(tv.Value)
	}
	return ""
}

type namedNode struct {
	name string
	node ast.Node
}

// declarations splits a top-level declaration into its named parts: a
// function or method, or each spec of a const, var or type block.
func declarations(decl ast.Decl) []namedNode {
	switch d := decl.(type) {
	case *ast.FuncDecl:
		name := d.Name.Name
		if d.Recv != nil && len(d.Recv.List) > 0 {
			name = receiverType(d.Recv.List[0].Type) + "." + name
		}
		return []namedNode{{name, d}}
	case *ast.GenDecl:
		var out []namedNode
		for _, spec := range d.Specs {
			switch s := spec.(type) {
			case *ast.ValueSpec:
				out = append(out, namedNode{s.Names[0].Name, s})
			case *ast.TypeSpec:
				out = append(out, namedNode{s.Name.Name, s})
			}
		}
		return out
	}
	return nil
}

func receiverType(expr ast.Expr) string {
	switch e := expr.(type) {
	case *ast.StarExpr:
		return receiverType(e.X)
	case *ast.IndexExpr:
		return receiverType(e.X)
	case *ast.IndexListExpr:
		return receiverType(e.X)
	case *ast.Ident:
		return e.Name
	}
	return ""
}
