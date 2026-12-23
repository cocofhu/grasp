package archguard

import (
	"go/ast"
	"maps"
	"path"
	"slices"
	"strings"
	"testing"

	"golang.org/x/tools/go/packages"
)

const (
	changesPackage  = coreImportPrefix + "plugins/workspace-changes"
	opsPackage      = coreImportPrefix + "plugins/agent-loop/execution"
	projectsPackage = coreImportPrefix + "plugins/projects/workspaces"
	queuePackage    = coreImportPrefix + "plugins/conversation/queue"
	wirePackage     = coreImportPrefix + "plugins/conversation/records/api/chatref"
	gatewayPackage  = coreImportPrefix + "plugins/sandbox/gateway"
)

// Domain packages and runtime-independent use cases cannot reach the sandbox gateway.
func inspectGatewayBoundary(packages []*packages.Package, domains map[string]string) []finding {
	imports := make(map[string][]string)
	for _, pkg := range packages {
		for dep := range pkg.Imports {
			imports[pkg.PkgPath] = append(imports[pkg.PkgPath], dep)
		}
		slices.Sort(imports[pkg.PkgPath])
	}
	var findings []finding
	for _, pkg := range packages {
		if len(pkg.Imports) == 0 {
			for _, file := range pkg.Syntax {
				if len(file.Imports) > 0 {
					findings = append(findings, finding{location: pkg.PkgPath, detail: "architecture check did not load package imports"})
					break
				}
			}
		}
	}
	starts := append(slices.Sorted(maps.Keys(domains)),
		queuePackage, wirePackage,
		opsPackage, opsPackage+"/references", opsPackage+"/selection", opsPackage+"/handoff",
	)
	for _, start := range starts {
		if route := sandboxGatewayRoute(imports, start); len(route) > 0 {
			findings = append(findings, finding{location: strings.TrimPrefix(start, coreImportPrefix), detail: "business package reaches sandbox gateway management: " + strings.Join(route, " -> ")})
		}
	}
	return findings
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

func TestGatewayBoundary(t *testing.T) {
	runtime := coreImportPrefix + "plugins/sandbox/runtime"
	port := coreImportPrefix + "plugins/conversation/records/api"
	preview := coreImportPrefix + "plugins/sandbox/records/api"
	for _, tc := range []struct {
		name    string
		start   string
		imports map[string][]string
		want    []string
	}{
		{"capture adapter", changesPackage, map[string][]string{changesPackage: {coreImportPrefix + "plugins/projects/workspaces/api/changes/capture"}, coreImportPrefix + "plugins/projects/workspaces/api/changes/capture": {gatewayPackage + "/acp"}},
			[]string{"plugins/workspace-changes", "plugins/projects/workspaces/api/changes/capture", "plugins/sandbox/gateway/acp"}},
		{"project API", projectsPackage, map[string][]string{projectsPackage: {projectsPackage + "/api"}, projectsPackage + "/api": {gatewayPackage}},
			[]string{"plugins/projects/workspaces", "plugins/projects/workspaces/api", "plugins/sandbox/gateway"}},
		{"queue through runtime", queuePackage, map[string][]string{queuePackage: {runtime}, runtime: {gatewayPackage}},
			[]string{"plugins/conversation/queue", "plugins/sandbox/runtime", "plugins/sandbox/gateway"}},
		{"direct", wirePackage, map[string][]string{wirePackage: {gatewayPackage}},
			[]string{strings.TrimPrefix(wirePackage, coreImportPrefix), "plugins/sandbox/gateway"}},
		{"through the port", wirePackage, map[string][]string{wirePackage: {port}, port: {preview}}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := sandboxGatewayRoute(tc.imports, tc.start); !slices.Equal(got, tc.want) {
				t.Fatalf("route from %s = %v, want %v", path.Base(tc.start), got, tc.want)
			}
		})
	}
}

// A package loaded without packages.NeedImports must not pass the guard.
func TestGatewayBoundaryRequiresLoadedImports(t *testing.T) {
	domains := map[string]string{projectsPackage: "projects"}
	p := &packages.Package{PkgPath: projectsPackage, Syntax: []*ast.File{{Imports: []*ast.ImportSpec{{}}}}}
	if issues := inspectGatewayBoundary([]*packages.Package{p}, domains); len(issues) != 1 || !strings.Contains(issues[0].detail, "did not load") {
		t.Fatalf("expected a missing dependency graph, got %v", issues)
	}
	p.Imports = map[string]*packages.Package{gatewayPackage: {}}
	if issues := inspectGatewayBoundary([]*packages.Package{p}, domains); len(issues) != 1 || !strings.Contains(issues[0].detail, "plugins/projects/workspaces -> plugins/sandbox/gateway") {
		t.Fatalf("expected a forbidden gateway dependency, got %v", issues)
	}
}

// Domain ownership, including subpackages, comes from the manifest rather than a fixed list.
func TestGatewayBoundaryIncludesNewDomainPackages(t *testing.T) {
	key := coreImportPrefix + "internal/example/api"
	adapter := coreImportPrefix + "internal/example/adapter"
	pkgs := []*packages.Package{
		{PkgPath: key, Imports: map[string]*packages.Package{adapter: {}}},
		{PkgPath: adapter, Imports: map[string]*packages.Package{gatewayPackage: {}}},
	}
	if issues := inspectGatewayBoundary(pkgs, nil); len(issues) != 0 {
		t.Fatalf("runtime adapter should be allowed: %v", issues)
	}
	issues := inspectGatewayBoundary(pkgs, map[string]string{key: "example"})
	if len(issues) != 1 || !strings.Contains(issues[0].detail, "internal/example/api -> internal/example/adapter -> plugins/sandbox/gateway") {
		t.Fatalf("expected a transitive domain dependency: %v", issues)
	}
}
