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
	want := map[string]bool{"registry": true, "lifecycle": true, "scope": true}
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

// TestServerInternalImports prevents a new business service entering the server
// through a transitive import. Configuration may compose plugin settings. The
// generated schema root separately connects the selected table providers.
func TestServerInternalImports(t *testing.T) {
	cmd := exec.CommandContext(t.Context(), "go", "list", "-deps", "-f", "{{.ImportPath}} {{join .Imports \" \"}}", "./cmd/grasp")
	cmd.Dir = "../.."
	data, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		row, ok := strings.CutPrefix(line, coreImportPrefix+"internal/")
		if !ok {
			continue
		}
		pkg, imports, _ := strings.Cut(row, " ")
		switch pkg {
		case "serverschema":
			continue
		case "apperr", "config", "config/source", "lang", "logging", "prompts", "shutdown", "textutil", "version":
		default:
			t.Errorf("server links internal/%s, keep business code inside its plugin", pkg)
		}
		for dep := range strings.FieldsSeq(imports) {
			if !strings.HasPrefix(dep, pluginImportPrefix) {
				continue
			}
			if pkg == "config" && strings.HasSuffix(dep, "/settings") {
				continue
			}
			t.Errorf("internal/%s depends directly on %s", pkg, dep)
		}
	}
}
