package archguard

import (
	"path"
	"slices"
	"strings"
	"testing"

	"golang.org/x/tools/go/packages"
)

const (
	queuePackage   = coreImportPrefix + "internal/chatsession"
	wirePackage    = coreImportPrefix + "internal/conversationwire"
	gatewayPackage = coreImportPrefix + "internal/sandboxgw"
)

// Queue persistence and conversation data must remain independent of sandbox management.
func inspectSessionSandboxBoundary(packages []*packages.Package) []finding {
	imports := make(map[string][]string)
	for _, pkg := range packages {
		for dep := range pkg.Imports {
			imports[pkg.PkgPath] = append(imports[pkg.PkgPath], dep)
		}
		slices.Sort(imports[pkg.PkgPath])
	}
	var findings []finding
	for _, start := range []string{queuePackage, wirePackage} {
		if route := sandboxGatewayRoute(imports, start); len(route) > 0 {
			findings = append(findings, finding{location: strings.TrimPrefix(start, coreImportPrefix), detail: "conversation data reaches sandbox gateway management: " + strings.Join(route, " -> ")})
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
		{"queue through runtime", queuePackage, map[string][]string{queuePackage: {runtime}, runtime: {gatewayPackage}},
			[]string{"internal/chatsession", "internal/runtime", "internal/sandboxgw"}},
		{"direct", wirePackage, map[string][]string{wirePackage: {gatewayPackage}},
			[]string{strings.TrimPrefix(wirePackage, coreImportPrefix), "internal/sandboxgw"}},
		{"through the port", wirePackage, map[string][]string{wirePackage: {port}, port: {preview}}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := sandboxGatewayRoute(tc.imports, tc.start); !slices.Equal(got, tc.want) {
				t.Fatalf("route from %s = %v, want %v", path.Base(tc.start), got, tc.want)
			}
		})
	}
}
