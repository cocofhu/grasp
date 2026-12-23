// Package enumguard checks string enums and bare literals in server code.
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
	serverModule        = "github.com/cocofhu/grasp"
	workspaceToolKindID = serverModule + "/plugins/agent/api/grants.WorkspaceToolKind"
	errorCodeID         = serverModule + "/kernel/errors.Code"
)

type rule int

const (
	typedConstant rule = iota
	plainBinding
	sqlLiteral
	invalidMarker
	interfaceComparison
	plainEnumField
)

type finding struct {
	pos     token.Position
	path    string
	decl    string
	rule    rule
	value   string // a literal, or the Rule 7 field key
	message string
}

func TestNoEnumLiterals(t *testing.T) {
	root := serverRoot(t)
	pkgs := loadServerPackages(t, root)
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
	var fieldHits []finding
	for _, pkg := range pkgs {
		for _, hit := range guard.check(t, root, pkg) {
			switch {
			case hit.rule == plainEnumField:
				fieldHits = append(fieldHits, hit)
			case hit.canAllow() && strings.TrimSpace(allowed[hit.decl]) != "":
				used[hit.decl] = true
			default:
				t.Errorf("%s:%d:%d: %s", hit.path, hit.pos.Line, hit.pos.Column, hit.message)
			}
		}
	}
	for key, reason := range allowed {
		if path, declaration, ok := strings.Cut(key, "#"); !ok || path == "" || declaration == "" {
			t.Errorf("%s: allowlist entries must use path#Decl", key)
		}
		if strings.TrimSpace(reason) == "" {
			t.Errorf("%s: allowlist entry has no reason", key)
		}
		if !used[key] {
			t.Errorf("%s: allowlist entry matches no permitted literal; remove it", key)
		}
	}
	for _, message := range fieldAllowlistDiagnostics(fieldHits, readFieldAllowlist(t)) {
		t.Error(message)
	}
}

func (f finding) canAllow() bool { return f.rule == plainBinding }

func TestGuardSample(t *testing.T) {
	root := serverRoot(t)
	const fixture = "./internal/enumguard/testdata/sample"
	pkgs := load(t, root, "./plugins/conversation/records/api/message", "./plugins/conversation/records/api/sessionstate", "./plugins/agent/api/grants", "./kernel/errors", fixture)
	guard := newGuard(t, pkgs)
	for _, pkg := range pkgs {
		if pkg.PkgPath != serverModule+strings.TrimPrefix(fixture, ".") {
			continue
		}
		var want, got []string
		for _, file := range pkg.GoFiles {
			data, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			for i, line := range strings.Split(string(data), "\n") {
				if strings.HasSuffix(line, "// want") {
					want = append(want, fmt.Sprintf("%s:%d", filepath.Base(file), i+1))
				}
			}
		}
		for _, hit := range append(guard.check(t, root, pkg), bareFindings(t, root, pkg)...) {
			position := fmt.Sprintf("%s:%d", filepath.Base(hit.path), hit.pos.Line)
			got = append(got, position)
			t.Logf("%s: %s", position, hit.message)
		}
		slices.Sort(want)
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

func loadServerPackages(t *testing.T, root string) []*packages.Package {
	t.Helper()
	return load(t, root, "./...")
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
	enums   map[string]enumDefinition
	invalid map[*ast.TypeSpec]bool
	columns map[string]map[string]bool // SQL column or map key, known values
}

type enumDefinition struct {
	filename    string
	packagePath string
	packageName string
	constants   map[string]string // value to constant name
}

func newGuard(t *testing.T, pkgs []*packages.Package) enumGuard {
	t.Helper()
	guard := enumGuard{
		enums:   map[string]enumDefinition{},
		invalid: map[*ast.TypeSpec]bool{},
		columns: map[string]map[string]bool{"status": {}, "kind": {}},
	}
	for _, pkg := range pkgs {
		guard.collectTypes(pkg)
	}
	for _, pkg := range pkgs {
		guard.collectConstants(pkg)
	}
	for name, enum := range guard.enums {
		if len(enum.constants) == 0 {
			t.Errorf("no constants found for %s in its declaration file", name)
		}
	}
	return guard
}

func (g enumGuard) collectTypes(pkg *packages.Package) {
	for _, file := range pkg.Syntax {
		for _, decl := range file.Decls {
			group, ok := decl.(*ast.GenDecl)
			if !ok || group.Tok != token.TYPE {
				continue
			}
			for _, spec := range group.Specs {
				spec := spec.(*ast.TypeSpec)
				if !hasEnumMarker(pkg.Fset, group, spec) {
					continue
				}
				obj := pkg.TypesInfo.Defs[spec.Name].(*types.TypeName)
				if obj.IsAlias() || !types.Identical(obj.Type().Underlying(), types.Typ[types.String]) {
					g.invalid[spec] = true
					continue
				}
				g.enums[namedTypeID(obj.Type())] = enumDefinition{
					filename:    pkg.Fset.Position(spec.Pos()).Filename,
					packagePath: pkg.PkgPath,
					packageName: pkg.Name,
					constants:   map[string]string{},
				}
			}
		}
	}
}

// Error declarations are split between the kernel and the checked output of
// gen-errcodes. Only the generator's exact package and filename are eligible.
func (g enumGuard) declarationFile(id, pkg, file string) bool {
	if g.enums[id].filename == file {
		return true
	}
	if id != errorCodeID || filepath.Base(file) != "codes_gen.go" {
		return false
	}
	name, ok := strings.CutPrefix(pkg, serverModule+"/plugins/")
	plugin, rest, _ := strings.Cut(name, "/")
	return ok && plugin != "" && rest == "api/errcodes"
}

func (g enumGuard) collectConstants(pkg *packages.Package) {
	scope := pkg.Types.Scope()
	for _, name := range scope.Names() {
		c, ok := scope.Lookup(name).(*types.Const)
		if !ok || c.Val().Kind() != constant.String {
			continue
		}
		typeID := namedTypeID(c.Type())
		enum, ok := g.enums[typeID]
		if !ok || !g.declarationFile(typeID, pkg.PkgPath, pkg.Fset.Position(c.Pos()).Filename) {
			continue
		}
		value := constant.StringVal(c.Val())
		enum.constants[value] = name
		if value == "" {
			continue // the zero value is not a persisted status
		}
		switch {
		case typeID == workspaceToolKindID:
			g.columns["kind"][value] = true
		case strings.HasSuffix(typeID, "Status"), strings.HasSuffix(typeID, "State"):
			g.columns["status"][value] = true
		}
	}
}

func hasEnumMarker(fset *token.FileSet, group *ast.GenDecl, spec *ast.TypeSpec) bool {
	doc := spec.Doc
	if doc == nil && len(group.Specs) == 1 {
		doc = group.Doc
	}
	if doc == nil {
		return false
	}
	last := doc.List[len(doc.List)-1]
	return last.Text == "//grasp:enum" &&
		fset.PositionFor(last.End(), false).Line+1 == fset.PositionFor(spec.Pos(), false).Line
}

func (g enumGuard) check(t *testing.T, root string, pkg *packages.Package) []finding {
	t.Helper()
	var out []finding
	info := pkg.TypesInfo
	bindings := checkBindings(pkg.PkgPath)
	for _, file := range pkg.Syntax {
		filename := pkg.Fset.Position(file.Pos()).Filename
		path, err := filepath.Rel(root, filename)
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
				constSpec := isConstSpec(info, d.node)
				if constSpec {
					g.checkConstantAliases(info, d.node.(*ast.ValueSpec), filename, report)
				}
				ast.Inspect(d.node, func(n ast.Node) bool {
					return g.inspectNode(info, n, pkg.PkgPath, filename, key, constSpec, bindings, report)
				})
			}
		}
	}
	return out
}

func (g enumGuard) inspectNode(info *types.Info, n ast.Node, pkgPath, filename, key string, constSpec, bindings bool, report func(rule, ast.Node, string, string)) bool {
	if spec, ok := n.(*ast.TypeSpec); ok && g.invalid[spec] {
		report(invalidMarker, spec.Name, "", "//grasp:enum requires a named type with underlying type string")
	}
	if expr, ok := n.(ast.Expr); ok {
		enum, value, bad := g.enumExpression(info, expr)
		if bad && (!constSpec || !g.declarationFile(enum, pkgPath, filename)) {
			report(typedConstant, expr, value, g.typeMessage(pkgPath, enum, value))
			return false // a folded expression needs only one diagnostic
		}
	}
	if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING {
		value, _ := strconv.Unquote(lit.Value)
		if hardCodedStatus.MatchString(value) {
			report(sqlLiteral, lit, value, "status hard-coded in SQL text; bind it as a query argument")
		}
	}
	g.checkInterfaceComparisons(info, n, func(expr ast.Expr, message string) {
		report(interfaceComparison, expr, "", message)
	})
	g.checkFieldComparisons(info, n, func(expr ast.Expr, key, message string) {
		report(plainEnumField, expr, key, message)
	})
	if bindings {
		g.checkBindings(info, n, func(expr ast.Expr, column, value string) {
			report(plainBinding, expr, value, fmt.Sprintf("%q used for %s as a plain string; use the matching models constant, or add %q to enumguard/allowlist.json with the reason if it is another concept", value, column, key))
		})
	}
	return true
}

func (g enumGuard) checkInterfaceComparisons(info *types.Info, node ast.Node, report func(ast.Expr, string)) {
	compare := func(expr ast.Expr, against types.Type) {
		if _, ok := against.Underlying().(*types.Interface); !ok {
			return
		}
		if _, ok := against.(*types.TypeParam); ok {
			return
		}
		enumType := info.TypeOf(expr)
		if _, ok := g.enums[namedTypeID(enumType)]; !ok {
			return
		}
		name := types.TypeString(enumType, (*types.Package).Name)
		report(expr, fmt.Sprintf("comparing an interface with %s; an interface holding a plain string never equals it. Compare with string(%s), or assert the value to %s first",
			name, types.ExprString(expr), name))
	}
	switch n := node.(type) {
	case *ast.BinaryExpr:
		if n.Op == token.EQL || n.Op == token.NEQ {
			compare(n.X, info.TypeOf(n.Y))
			compare(n.Y, info.TypeOf(n.X))
		}
	case *ast.SwitchStmt:
		if n.Tag == nil {
			return
		}
		for _, stmt := range n.Body.List {
			for _, expr := range stmt.(*ast.CaseClause).List {
				compare(expr, info.TypeOf(n.Tag))
			}
		}
	}
}

func isConstSpec(info *types.Info, n ast.Node) bool {
	spec, ok := n.(*ast.ValueSpec)
	if !ok {
		return false
	}
	_, ok = info.Defs[spec.Names[0]].(*types.Const)
	return ok
}

func (g enumGuard) checkConstantAliases(info *types.Info, spec *ast.ValueSpec, filename string, report func(rule, ast.Node, string, string)) {
	for i, name := range spec.Names {
		obj, ok := info.Defs[name].(*types.Const)
		if !ok {
			continue
		}
		enum := namedTypeID(obj.Type())
		definition, ok := g.enums[enum]
		if !ok || g.declarationFile(enum, obj.Pkg().Path(), filename) {
			continue
		}
		if i < len(spec.Values) {
			value := ast.Unparen(spec.Values[i])
			// Re-exports of an enum must refer to an existing constant of that type.
			if ref := referencedConstant(info, value); obj.Pkg().Path() != definition.packagePath && ref != nil && types.Identical(ref.Type(), obj.Type()) {
				continue
			}
			if _, _, bad := g.enumExpression(info, value); bad {
				continue // the expression walk reports the literal itself
			}
		}
		report(typedConstant, name, "", fmt.Sprintf("%s is a constant of %s; declare it in the type's file %s/%s", name.Name, enum, definition.packagePath, filepath.Base(definition.filename)))
	}
}

func (g enumGuard) enumExpression(info *types.Info, expr ast.Expr) (enum, value string, bad bool) {
	if expr != ast.Unparen(expr) {
		return "", "", false
	}
	tv := info.Types[expr]
	enum = namedTypeID(tv.Type)
	if g.enums[enum].constants == nil || tv.Value == nil || tv.Value.Kind() != constant.String {
		return "", "", false
	}
	// go/types gives an untyped alias the enum type at the use site. Check the
	// original object's type to distinguish it from an actual enum constant.
	if c := referencedConstant(info, expr); c != nil && namedTypeID(c.Type()) == enum {
		return "", "", false
	}
	return enum, constant.StringVal(tv.Value), true
}

func referencedConstant(info *types.Info, expr ast.Expr) *types.Const {
	var obj types.Object
	switch expr := expr.(type) {
	case *ast.Ident:
		obj = info.Uses[expr]
	case *ast.SelectorExpr:
		obj = info.Uses[expr.Sel]
	}
	c, _ := obj.(*types.Const)
	return c
}

func (g enumGuard) typeMessage(pkgPath, enum, value string) string {
	definition := g.enums[enum]
	displayType := strings.TrimPrefix(enum, definition.packagePath+".")
	prefix := ""
	if pkgPath != definition.packagePath {
		prefix = definition.packageName + "."
	}
	if enum == errorCodeID {
		return fmt.Sprintf("%q used as %s%s; declare it in the owning plugin errors.yaml and use the generated constant", value, prefix, displayType)
	}
	if name := definition.constants[value]; name != "" {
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
	case "handlers", "models", "conversation/api", "conversation/internal/store", "conversationops/session":
		return true
	}
	return path == serverModule+"/internal/enumguard/testdata/sample"
}

const enumSQLColumn = "(\"(?:status|kind)\"|\x60(?:status|kind)\x60|\\b(?:status|kind)\\b)"
const statusSQLOperator = "(?:=|<>|!=|\\b(?:not\\s+)?in\\b)"

var (
	sqlToken        = regexp.MustCompile("'(?:[^']|'')*'|\"(?:[^\"]|\"\")*\"|\x60[^\x60]*\x60|\\?")
	bindingColumn   = regexp.MustCompile("(?i)" + enumSQLColumn + "\\s*" + statusSQLOperator + "\\s*(?:\\(\\s*(?:\\?\\s*,\\s*)*)?$")
	hardCodedStatus = regexp.MustCompile("(?i)(?:\"status\"|\x60status\x60|\\bstatus\\b)\\s*" + statusSQLOperator + "\\s*\\(?\\s*'(?:[^']|'')*'")
)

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
	case *ast.AssignStmt:
		if n.Tok != token.ASSIGN || len(n.Lhs) != len(n.Rhs) {
			return
		}
		for i, target := range n.Lhs {
			if index, ok := ast.Unparen(target).(*ast.IndexExpr); ok && isStringAnyMap(info.TypeOf(index.X)) {
				g.checkBindingValue(info, n.Rhs[i], stringConstant(info, index.Index), report)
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
	if t == nil {
		return false
	}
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
