package main

import (
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/buildmanifest"
)

func TestBrowserUsesProductSelectionAndNotGoPhase(t *testing.T) {
	root := t.TempDir()
	carrier := buildmanifest.Plugin{Name: "web", Web: true}
	service := buildmanifest.Plugin{Name: "agent", Service: true, Web: true}
	p := []buildmanifest.Plugin{service, {Name: "storage", Service: true}}
	got, err := renderWeb(root, p)
	if err != nil || strings.Contains(string(got), "plugins/agent") {
		t.Fatalf("headless imports UI: %s, %v", got, err)
	}
	p = append(p, carrier)
	if _, err = renderWeb(root, p); err == nil || !strings.Contains(err.Error(), "agent/web/plugin.ts") {
		t.Fatalf("missing service UI: %v", err)
	}
	fixture(t, root, "plugins/agent/web/plugin.ts", "export default {}")
	p = append(p, buildmanifest.Plugin{Name: "search", Web: true, Extension: true, Parts: []string{"files"}})
	fixture(t, root, "plugins/search/web/plugin.ts", "export default {}")
	if _, err = renderWeb(root, p); err == nil || !strings.Contains(err.Error(), "parts/files.ts") {
		t.Fatalf("missing part entry: %v", err)
	}
	fixture(t, root, "plugins/search/web/parts/files.ts", "export const sources = []")
	got, err = renderWeb(root, p)
	if err != nil || !strings.Contains(string(got), "registry.add('agent', feature_agent)") ||
		!strings.Contains(string(got), "...feature_search_files") ||
		strings.Contains(string(got), "plugins/web/") || strings.Contains(string(got), "storage") {
		t.Fatalf("selected UI: %s, %v", got, err)
	}
}

func TestArtifactReferenceRequiresProvider(t *testing.T) {
	err := run("../..", "cmd/gen-plugins/testdata/missing-artifact-provider.yaml", true)
	if err == nil || !strings.Contains(err.Error(), "missing provider") || !strings.Contains(err.Error(), "ReferenceAccess") {
		t.Fatalf("wanted a missing Artifact reference provider, got %v", err)
	}
}
