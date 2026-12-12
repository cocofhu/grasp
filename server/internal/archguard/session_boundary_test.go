package archguard

import (
	"go/ast"
	"go/types"
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/tools/go/packages"
)

const (
	enginePackage   = coreImportPrefix + "internal/engine"
	sessionExecutor = coreImportPrefix + "internal/engine/internal/sessionexec"
	sessionBridge   = "internal/engine/session_execution.go"
	gatewayPackage  = coreImportPrefix + "internal/sandboxgw"
)

// inspectSessionSandboxBoundary checks every engine package and all paths
// from the scheduler and executor to sandbox management.
func inspectSessionSandboxBoundary(root string, packages []*packages.Package) []finding {
	imports := make(map[string][]string)
	origins := make(map[string]string)
	for _, pkg := range packages {
		if pkg.PkgPath == enginePackage || strings.HasPrefix(pkg.PkgPath, enginePackage+"/") {
			origins[pkg.PkgPath] = strings.TrimPrefix(pkg.PkgPath, coreImportPrefix)
		}
		for _, file := range pkg.Syntax {
			var dependencies []string
			for _, spec := range file.Imports {
				dep, _ := strconv.Unquote(spec.Path.Value)
				dependencies = append(dependencies, dep)
			}
			imports[pkg.PkgPath] = append(imports[pkg.PkgPath], dependencies...)
			if within(root, pkg.Fset.Position(file.Package).Filename) == sessionBridge {
				origins[sessionBridge] = sessionBridge
				imports[sessionBridge] = append(dependencies, selectedFieldPackages(file, pkg)...)
			}
		}
	}
	var findings []finding
	for _, start := range slices.Sorted(maps.Keys(origins)) {
		if route := sandboxGatewayRoute(imports, start); len(route) != 0 {
			findings = append(findings, finding{
				location: origins[start],
				detail:   "workflow session execution reaches sandbox gateway management: " + strings.Join(route, " -> "),
			})
		}
	}
	return findings
}

// selectedFieldPackages catches access to the legacy runtime provider through
// an Engine field, which does not require an import in the dispatch file.
func selectedFieldPackages(file *ast.File, pkg *packages.Package) []string {
	var imports []string
	ast.Inspect(file, func(n ast.Node) bool {
		selector, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		field, ok := pkg.TypesInfo.Uses[selector.Sel].(*types.Var)
		if !ok || !field.IsField() {
			return true
		}
		typ := types.Unalias(field.Type())
		if ptr, ok := typ.(*types.Pointer); ok {
			typ = types.Unalias(ptr.Elem())
		}
		if named, ok := typ.(*types.Named); ok && named.Obj().Pkg() != nil {
			if from := named.Obj().Pkg().Path(); from != pkg.PkgPath {
				imports = append(imports, from)
			}
		}
		return true
	})
	return imports
}

func sandboxGatewayRoute(imports map[string][]string, start string) []string {
	previous := map[string]string{start: ""}
	queue := []string{start}
	for idx := 0; idx < len(queue); idx++ {
		current := queue[idx]
		if current == gatewayPackage || strings.HasPrefix(current, gatewayPackage+"/") {
			var route []string
			for step := current; step != ""; step = previous[step] {
				route = append(route, strings.TrimPrefix(step, coreImportPrefix))
			}
			slices.Reverse(route)
			return route
		}
		for _, dep := range imports[current] {
			if _, seen := previous[dep]; !seen {
				previous[dep] = current
				queue = append(queue, dep)
			}
		}
	}
	return nil
}

func TestWorkflowSessionSandboxBoundary(t *testing.T) {
	runtime := coreImportPrefix + "internal/runtime"
	port := coreImportPrefix + "internal/engine/api"
	preview := coreImportPrefix + "internal/sandbox/api/previewbinding"
	for _, tc := range []struct {
		name    string
		start   string
		imports map[string][]string
		want    []string
	}{
		{"scheduler through runtime", enginePackage, map[string][]string{enginePackage: {runtime}, runtime: {gatewayPackage}},
			[]string{"internal/engine", "internal/runtime", "internal/sandboxgw"}},
		{"direct", sessionExecutor, map[string][]string{sessionExecutor: {gatewayPackage}},
			[]string{strings.TrimPrefix(sessionExecutor, coreImportPrefix), "internal/sandboxgw"}},
		{"through runtime", sessionBridge, map[string][]string{sessionBridge: {runtime}, runtime: {gatewayPackage}},
			[]string{sessionBridge, "internal/runtime", "internal/sandboxgw"}},
		{"through the port", sessionExecutor, map[string][]string{sessionExecutor: {port}, port: {preview}}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := sandboxGatewayRoute(tc.imports, tc.start); !slices.Equal(got, tc.want) {
				t.Fatalf("route from %s = %v, want %v", path.Base(tc.start), got, tc.want)
			}
		})
	}
}
