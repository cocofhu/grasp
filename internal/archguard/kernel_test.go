package archguard

import (
	"os/exec"
	"strings"
	"testing"
)

// TestKernelDependencies checks the complete compiled import closure, including
// packages that enter through a transitive import or an anonymous initializer.
func TestKernelDependencies(t *testing.T) {
	cmd := exec.CommandContext(t.Context(), "go", "list", "-deps", "-f", "{{if not .Standard}}{{.ImportPath}}{{end}}", "./kernel/...")
	cmd.Dir = "../.."
	data, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("list kernel dependencies: %v\n%s", err, data)
	}
	want := map[string]bool{"errors": true, "i18n": true, "config": true, "registry": true, "lifecycle": true, "scope": true}
	for path := range strings.FieldsSeq(string(data)) {
		name, ok := strings.CutPrefix(path, "github.com/cocofhu/grasp/kernel/")
		if !ok || !want[name] {
			t.Errorf("kernel depends on %s outside the kernel and standard library", path)
			continue
		}
		delete(want, name)
	}
	for missing := range want {
		t.Errorf("missing kernel package %s", missing)
	}
}

// TestServerInternalImports checks the linked server, including blank imports.
// The root internal tree belongs to build tools and test support only.
func TestServerInternalImports(t *testing.T) {
	cmd := exec.CommandContext(t.Context(), "go", "list", "-deps", "-f", "{{.ImportPath}}", "./cmd/grasp")
	cmd.Dir = "../.."
	data, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("list server dependencies: %v\n%s", err, data)
	}
	for pkg := range strings.FieldsSeq(string(data)) {
		if strings.HasPrefix(pkg, coreImportPrefix+"internal/") {
			t.Errorf("production server links %s from build or test support", pkg)
		}
	}
}
