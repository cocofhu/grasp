package archguard

import (
	"go/ast"
	"path"
	"slices"
	"strings"
	"testing"

	"golang.org/x/tools/go/packages"
)

const (
	changesPackage  = coreImportPrefix + "internal/changes"
	opsPackage      = coreImportPrefix + "internal/conversationops"
	projectsPackage = coreImportPrefix + "internal/projects"
	queuePackage    = coreImportPrefix + "internal/turnqueue"
	wirePackage     = coreImportPrefix + "internal/conversationwire"
	gatewayPackage  = coreImportPrefix + "internal/gateway"
)

// The session adapter owns gateway integration. Git and conversation use cases need only their specific ports.
func inspectSessionSandboxBoundary(packages []*packages.Package) []finding {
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
	for _, start := range []string{
		projectsPackage, changesPackage, changesPackage + "/api/capture", queuePackage, wirePackage,
		opsPackage, opsPackage + "/references", opsPackage + "/selection", opsPackage + "/handoff",
	} {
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

func TestSessionSandboxBoundary(t *testing.T) {
	runtime := coreImportPrefix + "internal/runtime"
	port := coreImportPrefix + "internal/conversation/api"
	preview := coreImportPrefix + "internal/sandbox/api/previewbinding"
	for _, tc := range []struct {
		name    string
		start   string
		imports map[string][]string
		want    []string
	}{
		{"capture adapter", changesPackage, map[string][]string{changesPackage: {changesPackage + "/api/capture"}, changesPackage + "/api/capture": {gatewayPackage + "/acp"}},
			[]string{"internal/changes", "internal/changes/api/capture", "internal/gateway/acp"}},
		{"project API", projectsPackage, map[string][]string{projectsPackage: {projectsPackage + "/api"}, projectsPackage + "/api": {gatewayPackage}},
			[]string{"internal/projects", "internal/projects/api", "internal/gateway"}},
		{"queue through runtime", queuePackage, map[string][]string{queuePackage: {runtime}, runtime: {gatewayPackage}},
			[]string{"internal/turnqueue", "internal/runtime", "internal/gateway"}},
		{"direct", wirePackage, map[string][]string{wirePackage: {gatewayPackage}},
			[]string{strings.TrimPrefix(wirePackage, coreImportPrefix), "internal/gateway"}},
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
func TestSessionBoundaryRequiresLoadedImports(t *testing.T) {
	p := &packages.Package{PkgPath: projectsPackage, Syntax: []*ast.File{{Imports: []*ast.ImportSpec{{}}}}}
	if issues := inspectSessionSandboxBoundary([]*packages.Package{p}); len(issues) != 1 || !strings.Contains(issues[0].detail, "did not load") {
		t.Fatalf("expected a missing dependency graph, got %v", issues)
	}
	p.Imports = map[string]*packages.Package{gatewayPackage: {}}
	if issues := inspectSessionSandboxBoundary([]*packages.Package{p}); len(issues) != 1 || !strings.Contains(issues[0].detail, "internal/projects -> internal/gateway") {
		t.Fatalf("expected a forbidden gateway dependency, got %v", issues)
	}
}
