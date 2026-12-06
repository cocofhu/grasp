package enumguard

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"golang.org/x/tools/go/packages"
)

const literalBaseline = "literal_baseline.json"

var (
	initBaseline   = flag.Bool("init", false, "generate a missing enumguard literal baseline")
	shrinkBaseline = flag.Bool("shrink", false, "remove resolved enumguard baseline violations")
	bareWord       = regexp.MustCompile(`^[a-z][a-z0-9]*(_[a-z0-9]+)*$`)
	enumFields     = []string{
		"Status", "State", "Kind", "Role", "Purpose", "Mode", "Source", "Phase", "Type",
		"Op", "Outcome", "Access", "Scope", "Position", "SecretKind", "Interaction",
		"Backend", "RecoveryKind", "RecoveryPhase",
	}
)

func TestNoBareLiterals(t *testing.T) {
	root := serverRoot(t)
	var hits []finding
	for _, pkg := range load(t, root, "./...") {
		path := strings.TrimPrefix(pkg.PkgPath, serverModule+"/")
		if !(strings.HasPrefix(path, "internal/") || strings.HasPrefix(path, "cmd/")) ||
			strings.Contains("/"+path+"/", "/testdata/") ||
			strings.HasPrefix(path+"/", "internal/enumguard/") {
			continue
		}
		hits = append(hits, bareFindings(t, root, pkg)...)
	}
	if err := reconcileBaseline(literalBaseline, hits, *initBaseline, *shrinkBaseline); err != nil {
		t.Error(err)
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
		for _, decl := range file.Decls {
			for _, d := range declarations(decl) {
				report := func(lit *ast.BasicLit, message string) {
					out = append(out, finding{
						pos: pkg.Fset.Position(lit.Pos()), path: path,
						decl: path + "#" + d.name, message: message,
					})
				}
				ast.Inspect(d.node, func(n ast.Node) bool {
					checkBareNode(pkg.TypesInfo, n, report)
					return true
				})
			}
		}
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
	case *ast.CompositeLit:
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

func reconcileBaseline(path string, hits []finding, init, shrink bool) error {
	if init && shrink {
		return errors.New("-init and -shrink cannot be combined")
	}
	current := map[string]int{}
	for _, hit := range hits {
		current[hit.decl]++
	}
	if init {
		return writeBaseline(path, current, true)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var baseline map[string]int
	if err := json.Unmarshal(data, &baseline); err != nil {
		return fmt.Errorf("invalid literal baseline: %w", err)
	}
	if baseline == nil {
		return errors.New("literal baseline must be an object")
	}

	var drift []string
	for _, hit := range hits {
		if current[hit.decl] > baseline[hit.decl] {
			drift = append(drift, fmt.Sprintf("%s:%d:%d: %s", hit.path, hit.pos.Line, hit.pos.Column, hit.message))
		}
	}
	for key, count := range baseline {
		if count < 0 {
			drift = append(drift, fmt.Sprintf("baseline for %s has a negative count", key))
		} else if !shrink && (count == 0 || current[key] < count) {
			drift = append(drift, fmt.Sprintf("baseline for %s is %d but only %d remain; run the shrink command", key, count, current[key]))
		}
	}
	if len(drift) != 0 {
		slices.Sort(drift)
		return errors.New(strings.Join(drift, "\n"))
	}
	if shrink {
		return writeBaseline(path, current, false)
	}
	return nil
}

// Stage the new counts beside the destination so a failed write leaves the
// current baseline intact. Init cannot replace an existing baseline.
func writeBaseline(path string, counts map[string]int, init bool) error {
	data, err := json.MarshalIndent(counts, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".enumguard-baseline-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	_, writeErr := f.Write(append(data, '\n'))
	if err := errors.Join(writeErr, f.Close()); err != nil {
		return err
	}
	if err := os.Chmod(tmp, 0o644); err != nil {
		return err
	}
	if init {
		if err := os.Link(tmp, path); err != nil {
			return fmt.Errorf("initialize literal baseline: %w", err)
		}
		return nil
	}
	return os.Rename(tmp, path)
}
