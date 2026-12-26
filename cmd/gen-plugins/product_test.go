package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/cocofhu/grasp/internal/buildmanifest"
	"github.com/cocofhu/grasp/internal/openapi"
)

func TestProductsAreReproducibleAndTrimmed(t *testing.T) {
	for _, name := range []string{"full", "headless", "development", "minimal"} {
		t.Run(name, func(t *testing.T) {
			profile, api := reproducibleProduct(t, "profiles/"+name+".yaml")
			checkReferenceContract(t, name, at(api.Components, "schemas"))
			checkEmbedContract(t, profile, api.Paths)
			checkOwnedRoutes(t, profile, api)
			if name == "minimal" {
				checkMinimalComponents(t, api.Components)
			}
		})
	}
}

type productContract struct {
	Paths      map[string]object
	Components object
}

func emitProduct(t *testing.T, manifest, out string) ([]byte, []byte) {
	t.Helper()
	if err := writeProduct("../..", manifest, out); err != nil {
		t.Fatal(err)
	}
	read := func(file string) []byte {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(out, file))
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	return read("profile.json"), read("openapi.json")
}

func reproducibleProduct(t *testing.T, manifest string) (product, productContract) {
	t.Helper()
	out := t.TempDir()
	inventory, contract := emitProduct(t, manifest, out)
	next, again := emitProduct(t, manifest, out)
	if !bytes.Equal(inventory, next) || !bytes.Equal(contract, again) {
		t.Fatal("repeated generation changed the output")
	}
	var profile product
	var api productContract
	if err := json.Unmarshal(inventory, &profile); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(contract, &api); err != nil {
		t.Fatal(err)
	}
	return profile, api
}

func checkEmbedContract(t *testing.T, profile product, paths map[string]object) {
	t.Helper()
	web := slices.Contains(profile.Plugins, "web")
	artifacts := slices.Contains(profile.Plugins, "artifact")
	for _, surface := range []string{"chat", "image", "demo", "artifacts"} {
		path := "/embed/sessions/{sessionId}/" + surface
		want := web && (surface != "artifacts" || artifacts)
		item, published := paths[path]
		if published != want || slices.Contains(profile.Routes, "GET "+path) != want {
			t.Fatalf("wrong embed availability for %s", path)
		}
		if published && at(item, "get", "responses", "200") == nil {
			t.Fatalf("expected a successful Web response for %s", path)
		}
	}
	if web {
		return
	}
	for path := range paths {
		if strings.Contains(path, "/embed-") {
			t.Fatalf("headless product advertises %s", path)
		}
	}
}

func checkOwnedRoutes(t *testing.T, profile product, api productContract) {
	t.Helper()
	for owner, path := range map[string]string{
		"web":               "/",
		"page-harness":      "/preview-pick.js",
		"reference":         "/conversations/{id}/references/search",
		"artifact":          "/artifacts",
		"workspace-changes": "/conversations/{id}/changes",
		"conversation":      "/conversations/{id}/messages",
	} {
		if _, ok := api.Paths[path]; ok != slices.Contains(profile.Plugins, owner) {
			t.Fatalf("unexpected %s availability %t", path, ok)
		}
	}
}

func TestRejectStaleRoute(t *testing.T) {
	if _, err := openapi.Read("../..", []buildmanifest.Plugin{{Name: "absent", Routes: []string{"GET /unowned"}}}); err == nil || !strings.Contains(err.Error(), "unmatched plugin routes") {
		t.Fatalf("expected stale route failure, got %v", err)
	}
}

func checkReferenceContract(t *testing.T, name string, schemas object) {
	t.Helper()
	references := at(schemas, "ConversationSubmitInput", "properties", "references")
	if name == "minimal" {
		if references != nil || schemas["ReferenceSearchResult"] != nil {
			t.Fatal("reference contract present without plugin")
		}
		return
	}
	if references == nil {
		t.Fatal("missing reference input")
	}
	lanes := []any{"conversation", "github", "discussion", "artifact"}
	kinds := []any{"conversation", "github_issue", "github_pr", "github_discussion", "artifact"}
	candidates := []string{"ConversationReferenceCandidate", "GitHubReferenceCandidate", "ArtifactReferenceCandidate"}
	if name == "development" {
		lanes = []any{"conversation", "artifact"}
		kinds = []any{"conversation", "artifact"}
		candidates = []string{"ConversationReferenceCandidate", "ArtifactReferenceCandidate"}
	}
	options := at(schemas, "ConversationSubmitReference", "properties", "kind")["oneOf"].([]any)
	if len(options) != 1 || !slices.Equal(options[0].(object)["enum"].([]any), kinds) {
		t.Fatalf("wrong kinds %v", options)
	}
	if got := at(schemas, "BuiltinReferenceSearchLane")["enum"].([]any); !slices.Equal(got, lanes) {
		t.Fatalf("wrong lanes %v", got)
	}
	refs := at(schemas, "ReferenceSearchResult", "properties", "items", "items")["oneOf"].([]any)
	if len(refs) != len(candidates) {
		t.Fatalf("wrong candidates %v", refs)
	}
	for i, key := range candidates {
		if refs[i].(object)["$ref"] != refSchema(key)["$ref"] {
			t.Fatalf("unexpected candidate %v", refs[i])
		}
	}
}

const coreOnlyManifest = "cmd/gen-plugins/testdata/core-only.yaml"

func TestCoreOnlyProduct(t *testing.T) {
	minimal, _ := reproducibleProduct(t, "profiles/minimal.yaml")
	picker := slices.Index(minimal.Plugins, "page-harness")
	if picker < 0 {
		t.Fatal("minimal must still include Page Harness")
	}
	core, api := reproducibleProduct(t, coreOnlyManifest)
	want := slices.Delete(minimal.Plugins, picker, picker+1)
	if len(core.Plugins) != 11 || !slices.Equal(core.Plugins, want) {
		t.Fatalf("expected the 11 plugins from minimal without Page Harness %v, got %v", want, core.Plugins)
	}
	checkWithoutPageHarness(t, core, api)
	checkMinimalComponents(t, api.Components)
}

func TestCorePluginsRequired(t *testing.T) {
	root := coreGeneratorFixture(t)
	core, err := buildmanifest.Read(root, coreOnlyManifest)
	if err != nil {
		t.Fatal(err)
	}
	// Pin the failing dependency independently of the manifests. A different
	// consumer could still reject the selection if this edge became optional.
	want := map[string]string{
		"storage":        `identity -> missing service "storage"`,
		"code-hosting":   `conversation -> agent -> missing imported plugin "code-hosting"`,
		"identity":       `conversation -> agent -> missing imported plugin "identity"`,
		"conversation":   `agent-loop -> missing service "conversation"`,
		"agent":          `conversation -> missing imported plugin "agent"`,
		"agent-loop":     `http -> missing imported plugin "agent-loop"`,
		"sandbox":        `agent-loop -> missing service "sandbox"`,
		"projects":       `conversation -> missing imported plugin "projects"`,
		"preview-expose": `agent-loop -> sandbox -> mcp -> missing service "preview-expose"`,
		"mcp":            `agent-loop -> sandbox -> missing service "mcp"`,
		"http":           "identity adapter needs http",
	}
	if len(core.Plugins) != len(want) {
		t.Fatalf("expected %d core plugins, got %v", len(want), core.Plugins)
	}
	for i, name := range core.Plugins {
		t.Run(name, func(t *testing.T) {
			without := core
			without.Plugins = slices.Concat(core.Plugins[:i], core.Plugins[i+1:])
			data, err := yaml.Marshal(without)
			if err != nil {
				t.Fatal(err)
			}
			const reduced = "without.yaml"
			fixture(t, root, reduced, string(data))
			err = run(root, reduced, false)
			if diagnostic := want[name]; diagnostic == "" || err == nil || !strings.HasSuffix(err.Error(), diagnostic) {
				t.Fatalf("without %s: want %q, got %v", name, diagnostic, err)
			}
		})
	}
	if err := run(root, coreOnlyManifest, false); err != nil {
		t.Fatalf("restored core selection: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "cmd/grasp/plugins_gen.go")); err != nil {
		t.Fatalf("missing generated core registry: %v", err)
	}
}

// Run the real generator, including successful writes, outside the checkout.
func coreGeneratorFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for _, file := range []string{"go.mod", "go.sum", "architecture.json", coreOnlyManifest} {
		data, err := os.ReadFile(filepath.Join("../..", file))
		if err != nil {
			t.Fatal(err)
		}
		fixture(t, root, file, string(data))
	}
	for _, dir := range []string{"cmd/grasp/config", "kernel", "plugins", "sandbox-gateway/link"} {
		if err := os.CopyFS(filepath.Join(root, dir), os.DirFS(filepath.Join("../..", dir))); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestPageHarnessCanBeOmittedWithWeb(t *testing.T) {
	inventory, api := reproducibleProduct(t, "cmd/gen-plugins/testdata/without-page-harness.yaml")
	checkWithoutPageHarness(t, inventory, api)
	if !slices.Contains(inventory.Plugins, "web") || api.Paths["/"] == nil || api.Paths["/preview/{sessionId}/{port}/{path}"] == nil {
		t.Fatal("Web or mounted preview lost when excluding the picker")
	}
}

func checkWithoutPageHarness(t *testing.T, inventory product, api productContract) {
	t.Helper()
	checkEmbedContract(t, inventory, api.Paths)
	checkOwnedRoutes(t, inventory, api)
	if slices.Contains(inventory.Plugins, "page-harness") || slices.Contains(inventory.Routes, "GET /preview-pick.js") || api.Paths["/preview-pick.js"] != nil {
		t.Fatal("excluded picker leaked into the product")
	}
	if at(api.Components, "responses", "PageBridgeScript") != nil {
		t.Fatal("orphaned Page Harness response definition")
	}
}

func checkMinimalComponents(t *testing.T, components object) {
	t.Helper()
	for _, key := range []string{"ArtifactMetadata", "WorkspaceChangesView", "RootDoctorArtifactSession"} {
		if at(components, "schemas", key) != nil {
			t.Errorf("disabled schema %s remains", key)
		}
	}
	if at(components, "responses", "ArtifactDownloadBytes") != nil || at(components, "parameters", "PageSizeQuery") != nil {
		t.Fatal("unused shared definitions remain")
	}
	if at(components, "responses", "ArtifactUnauthorized") == nil || at(components, "schemas", "ArtifactListItem") == nil {
		t.Fatal("shared attachment or authorization contract was removed")
	}
}

func TestReferenceDownloadFollowsArtifactSource(t *testing.T) {
	const path = "/mcp/sessions/{sessionId}/references/{refId}"
	for _, manifest := range []string{"profiles/full.yaml", "profiles/development.yaml", "cmd/gen-plugins/testdata/web-without-artifact-with-reference.yaml"} {
		out := t.TempDir()
		if err := writeProduct("../..", manifest, out); err != nil {
			t.Fatal(err)
		}
		read := func(file string, target any) {
			t.Helper()
			data, err := os.ReadFile(filepath.Join(out, file))
			if err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(data, target); err != nil {
				t.Fatal(err)
			}
		}
		var profile product
		var doc object
		read("profile.json", &profile)
		read("openapi.json", &doc)
		want := slices.Contains(profile.Parts["reference"], "artifact")
		checkReferenceFilters(t, doc, slices.Contains(profile.Parts["reference"], "github"))
		if (at(doc, "paths", path) != nil) != want || slices.Contains(profile.Routes, "GET "+path) != want {
			t.Fatalf("%s: artifact download availability should be %t", manifest, want)
		}
		if at(doc, "paths", "/conversations/{id}/references/search") == nil {
			t.Fatal("missing conversation reference search")
		}
	}
}

func checkReferenceFilters(t *testing.T, doc object, enabled bool) {
	t.Helper()
	for path := range at(doc, "paths") {
		if !strings.HasSuffix(path, "/references/search") {
			continue
		}
		params := at(doc, "paths", path, "get")["parameters"].([]any)
		for _, name := range []string{"ReferenceStateQuery", "ReferenceKindQuery"} {
			has := slices.ContainsFunc(params, func(p any) bool { return p.(object)["$ref"] == "#/components/parameters/"+name })
			if has != enabled || (at(doc, "components", "parameters", name) != nil) != enabled {
				t.Fatalf("%s: expected %s present=%t", path, name, enabled)
			}
		}
	}
}
