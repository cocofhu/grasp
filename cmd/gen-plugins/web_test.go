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
		!strings.Contains(string(got), "...part_search__files") ||
		strings.Contains(string(got), "plugins/web/") || strings.Contains(string(got), "storage") {
		t.Fatalf("selected UI: %s, %v", got, err)
	}
}

func TestBrowserImportNamesSeparatePluginsAndParts(t *testing.T) {
	root := t.TempDir()
	plugins := []buildmanifest.Plugin{
		{Name: "web", Web: true},
		{Name: "search", Web: true, Parts: []string{"source", "source-files"}},
		{Name: "search-source", Web: true, Parts: []string{"files"}},
		{Name: "search-source-files", Web: true},
	}
	for _, p := range plugins[1:] {
		dir := "plugins/" + p.Name + "/web/"
		fixture(t, root, dir+"plugin.ts", "export default {}")
		for _, part := range p.Parts {
			fixture(t, root, dir+"parts/"+part+".ts", "export const sources = []")
		}
	}
	code, err := renderWeb(root, plugins)
	if err != nil {
		t.Fatal(err)
	}
	for _, call := range []string{
		"registry.add('search', feature_search, ...part_search__source, ...part_search__source_files)",
		"registry.add('search-source', feature_search_source, ...part_search_source__files)",
		"registry.add('search-source-files', feature_search_source_files)",
	} {
		if !strings.Contains(string(code), call) {
			t.Errorf("missing unique browser binding %q in %s", call, code)
		}
	}
}

func TestRenderToolsEmitsOnlyGroupsWithSelectedTools(t *testing.T) {
	_, web, err := renderTools([]buildmanifest.Plugin{
		{Name: "storage", Tools: []buildmanifest.Tool{{Name: "read", Group: "files"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	groups := string(web)
	if strings.Contains(groups, "tools: []") || !strings.Contains(groups, `{ key: 'files', tools: ["read"] }`) {
		t.Fatalf("unexpected tool groups: %s", groups)
	}
}
