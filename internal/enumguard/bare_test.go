package enumguard

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"golang.org/x/tools/go/packages"
)

var (
	bareWord   = regexp.MustCompile(`^[a-z][a-z0-9]*(_[a-z0-9]+)*$`)
	enumFields = []string{
		"Status", "State", "Kind", "Role", "Purpose", "Mode", "Source", "Phase", "Type",
		"Op", "Outcome", "Access", "Scope", "Position", "SecretKind", "Interaction",
		"Backend", "RecoveryKind", "RecoveryPhase",
	}
)

func TestNoBareLiterals(t *testing.T) {
	root := serverRoot(t)
	for _, pkg := range loadServerPackages(t, root) {
		path := strings.TrimPrefix(pkg.PkgPath, serverModule+"/")
		if !(strings.HasPrefix(path, "internal/") || strings.HasPrefix(path, "kernel/") || strings.HasPrefix(path, "cmd/") || strings.HasPrefix(path, "plugins/")) ||
			strings.Contains("/"+path+"/", "/testdata/") ||
			strings.HasPrefix(path+"/", "internal/enumguard/") {
			continue
		}
		for _, hit := range bareFindings(t, root, pkg) {
			t.Errorf("%s:%d:%d: %s", hit.path, hit.pos.Line, hit.pos.Column, hit.message)
		}
	}
}

func bareFindings(t *testing.T, root string, pkg *packages.Package) []finding {
	t.Helper()
	var out []finding
	for _, file := range pkg.Syntax {
		path, err := filepath.Rel(root, pkg.Fset.Position(file.Pos()).Filename)
		if err != nil {
			t.Fatal(err)
		}
		path = filepath.ToSlash(path)
		report := func(lit *ast.BasicLit, message string) {
			out = append(out, finding{
				pos: pkg.Fset.Position(lit.Pos()), path: path, message: message,
			})
		}
		ast.Inspect(file, func(n ast.Node) bool {
			checkBareNode(pkg.TypesInfo, n, report)
			return true
		})
	}
	return out
}

func checkBareNode(info *types.Info, node ast.Node, report func(*ast.BasicLit, string)) {
	comparison := func(expr ast.Expr, against types.Type) {
		if lit, value := bareLiteral(info, expr, against); lit != nil {
			report(lit, fmt.Sprintf("%q compared with a plain string; make the value set a //grasp:enum type, or name the external protocol value as a constant", value))
		}
	}
	fieldWrite := func(expr ast.Expr, owner types.Type, field types.Object) {
		v, ok := field.(*types.Var)
		if !ok || !v.IsField() || !slices.Contains(enumFields, v.Name()) {
			return
		}
		if lit, value := bareLiteral(info, expr, v.Type()); lit != nil {
			name := strings.TrimPrefix(types.TypeString(owner, (*types.Package).Name), "*")
			report(lit, fmt.Sprintf("%q written to %s.%s as a plain string; make the field a //grasp:enum type", value, name, v.Name()))
		}
	}

	switch n := node.(type) {
	case *ast.BinaryExpr:
		if n.Op == token.EQL || n.Op == token.NEQ {
			comparison(n.X, info.TypeOf(n.Y))
			comparison(n.Y, info.TypeOf(n.X))
		}
	case *ast.SwitchStmt:
		if n.Tag == nil || !types.Identical(info.TypeOf(n.Tag), types.Typ[types.String]) {
			return
		}
		for _, stmt := range n.Body.List {
			for _, expr := range stmt.(*ast.CaseClause).List {
				comparison(expr, info.TypeOf(n.Tag))
			}
		}
	case *ast.AssignStmt:
		checkBareAssignment(info, n, fieldWrite)
	case *ast.CompositeLit:
		checkBareComposite(info, n, fieldWrite)
	}
}

func checkBareAssignment(info *types.Info, n *ast.AssignStmt, fieldWrite func(ast.Expr, types.Type, types.Object)) {
	if n.Tok != token.ASSIGN || len(n.Lhs) != len(n.Rhs) {
		return
	}
	for i, target := range n.Lhs {
		if sel, ok := ast.Unparen(target).(*ast.SelectorExpr); ok {
			if field := info.Selections[sel]; field != nil {
				fieldWrite(n.Rhs[i], field.Recv(), field.Obj())
			}
		}
	}
}

func checkBareComposite(info *types.Info, n *ast.CompositeLit, fieldWrite func(ast.Expr, types.Type, types.Object)) {
	owner := info.TypeOf(n)
	if _, ok := owner.Underlying().(*types.Struct); !ok {
		return
	}
	for _, elt := range n.Elts {
		if kv, ok := elt.(*ast.KeyValueExpr); ok {
			if key, ok := kv.Key.(*ast.Ident); ok {
				fieldWrite(kv.Value, owner, info.Uses[key])
			}
		}
	}
}

func bareLiteral(info *types.Info, expr ast.Expr, target types.Type) (*ast.BasicLit, string) {
	lit, ok := ast.Unparen(expr).(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING || !types.Identical(target, types.Typ[types.String]) {
		return nil, ""
	}
	value := stringConstant(info, lit)
	if !bareWord.MatchString(value) {
		return nil, ""
	}
	return lit, value
}
