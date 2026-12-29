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
	for _, tt := range []struct {
		name    string
		sources []string
	}{
		{"full", []string{"conversation", "github", "artifact"}},
		{"headless", []string{"conversation", "github", "artifact"}},
		{"development", []string{"conversation", "artifact"}},
		{"minimal", nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			profile, api := reproducibleProduct(t, "../..", "profiles/"+tt.name+".yaml")
			checkReferenceContract(t, tt.sources, profile, api)
			checkOwnedRoutes(t, profile, api)
			if tt.name == "minimal" {
				checkMinimalComponents(t, api.Components)
			}
		})
	}
}

type productContract struct {
	Paths      map[string]object
	Components object
}

func emitProduct(t *testing.T, root, manifest, out string) ([]byte, []byte) {
	t.Helper()
	if err := writeProduct(root, manifest, out); err != nil {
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

func reproducibleProduct(t *testing.T, root, manifest string) (product, productContract) {
	t.Helper()
	out := t.TempDir()
	inventory, contract := emitProduct(t, root, manifest, out)
	next, again := emitProduct(t, root, manifest, out)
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

// Pin the full product's operations independently of the path selector.
var embedOperations = []string{
	"DELETE /embed-api/conversations/{sessionId}/queue/{turnId}",
	"GET /embed-api/conversations/{sessionId}",
	"GET /embed-api/conversations/{sessionId}/artifacts",
	"GET /embed-api/conversations/{sessionId}/chat",
	"GET /embed-api/conversations/{sessionId}/messages",
	"GET /embed-api/conversations/{sessionId}/messages/{messageId}/blobs/{blobId}",
	"GET /embed-api/conversations/{sessionId}/model-catalog",
	"GET /embed-api/conversations/{sessionId}/references/search",
	"GET /embed-api/origin/{sessionId}",
	"GET /embed/sessions/{sessionId}/artifacts",
	"GET /embed/sessions/{sessionId}/chat",
	"GET /embed/sessions/{sessionId}/demo",
	"GET /embed/sessions/{sessionId}/image",
	"GET /mcp/sessions/{sessionId}/embed-origin",
	"POST /api/conversations/{id}/embed-ticket",
	"POST /embed-api/conversations/{sessionId}/model",
	"POST /embed-api/conversations/{sessionId}/queue/review",
	"POST /embed-api/conversations/{sessionId}/queue/{turnId}/steer",
	"POST /embed-api/conversations/{sessionId}/turns",
	"POST /embed-api/conversations/{sessionId}/turns/cancel",
	"POST /embed-api/session",
	"PUT /embed-api/conversations/{sessionId}/queue",
}

func checkEmbedContract(t *testing.T, profile product, api productContract) {
	t.Helper()
	enabled := slices.Contains(profile.Plugins, "web") && slices.Contains(profile.Plugins, "page-harness")
	if slices.Contains(profile.Parts["page-harness"], "embed") != enabled {
		t.Errorf("expected drawer implementation selected=%t", enabled)
	}
	for _, name := range []string{"EmbedTicket", "ShareEmbedSession", "ShareEmbedOrigin"} {
		if (at(api.Components, "schemas", name) != nil) != enabled {
			t.Errorf("expected %s present=%t", name, enabled)
		}
	}
	for _, op := range embedOperations {
		method, path, _ := strings.Cut(op, " ")
		want := enabled
		switch {
		case strings.HasSuffix(path, "/artifacts"):
			want = enabled && slices.Contains(profile.Plugins, "artifact")
		case strings.HasSuffix(path, "/references/search"):
			want = enabled && slices.Contains(profile.Plugins, "reference")
		}
		checkProductOperation(t, profile, api, method, path, want)
		if want && strings.HasPrefix(path, "/embed/sessions/") && at(api.Paths[path], "get", "responses", "200") == nil {
			t.Errorf("expected a successful Web response for %s", path)
		}
	}
	for _, op := range profile.Routes {
		if strings.Contains(op, "/embed") && !slices.Contains(embedOperations, op) {
			t.Errorf("unexpected embedded operation %s", op)
		}
	}
}

func checkReviewContract(t *testing.T, api productContract) {
	t.Helper()
	const review = "ConversationActionReview"
	if at(api.Components, "schemas", review, "properties", "actions", "items", "properties", "callId")["type"] != "string" {
		t.Error("selected Chat contract lost the action review call ID")
	}
	for _, path := range []string{"/conversations/{id}/chat", "/embed-api/conversations/{sessionId}/chat"} {
		if api.Paths[path] == nil {
			continue
		}
		state := at(api.Paths[path], "get", "responses", "101", "x-websocket-queue-state")
		if at(state, "properties", "actionReview")["$ref"] != "#/components/schemas/"+review {
			t.Errorf("%s lost the review reference on the queue snapshot", path)
		}
	}
}

func checkOwnedRoutes(t *testing.T, profile product, api productContract) {
	t.Helper()
	checkEmbedContract(t, profile, api)
	checkReviewContract(t, api)
	checkSSHContract(t, profile, api)
	checkProductGET(t, profile, api, "/preview/{sessionId}/{port}/{path}", true)
	if !slices.Contains(profile.Plugins, "usage") {
		t.Error("missing usage ledger")
	}
	for _, path := range []string{"/api/stats/token", "/api/stats/token/events", "/api/stats/token/pricing"} {
		checkProductGET(t, profile, api, path, true)
	}
	if !slices.Contains(profile.Routes, "PUT /api/stats/token/pricing") || api.Paths["/stats/token/pricing"]["put"] == nil {
		t.Error("missing token pricing update")
	}
	checkProductGET(t, profile, api, "/api/stats/platform-status", true)
	for owner, path := range map[string]string{
		"web":               "/",
		"page-harness":      "/preview-pick.js",
		"reference":         "/api/conversations/{id}/references/search",
		"artifact":          "/api/artifacts",
		"workspace-changes": "/api/conversations/{id}/changes",
		"conversation":      "/api/conversations/{id}/messages",
	} {
		checkProductGET(t, profile, api, path, slices.Contains(profile.Plugins, owner))
	}
	const shares = "/api/conversations/{id}/artifacts/{artifactId}/versions/{rev}/shares"
	withArtifacts := slices.Contains(profile.Plugins, "artifact")
	checkProductGET(t, profile, api, shares, withArtifacts)
	checkProductOperation(t, profile, api, "PUT", shares+"/{target}", withArtifacts)
	checkProductOperation(t, profile, api, "DELETE", shares+"/{target}", withArtifacts)
	const changes = "/api/conversations/{id}/changes"
	selected := slices.Contains(profile.Plugins, "workspace-changes")
	checkProductGET(t, profile, api, changes+"/{snapshotId}/files/{fileId}", selected)
	checkProductOperation(t, profile, api, "POST", changes+"/refresh", selected)
}

func checkSSHContract(t *testing.T, profile product, api productContract) {
	t.Helper()
	selected := slices.Contains(profile.Plugins, "ssh-gateway")
	checkProductGET(t, profile, api, "/api/ssh-gateway", selected)
	for _, name := range []string{"InstallationSshGatewayDisabled", "InstallationSshGatewayEnabled"} {
		if (at(api.Components, "schemas", name) != nil) != selected {
			t.Errorf("expected %s present=%t", name, selected)
		}
	}
	checkProductGET(t, profile, api, "/api/me/ssh-keys", true)
	checkProductGET(t, profile, api, "/api/sandboxes/{id}/terminal", true)
	checkProductGET(t, profile, api, "/sandbox/{id}/{path}", true)
}

func checkProductGET(t *testing.T, profile product, api productContract, path string, want bool) {
	t.Helper()
	checkProductOperation(t, profile, api, "GET", path, want)
}

func checkProductOperation(t *testing.T, profile product, api productContract, method, path string, want bool) {
	t.Helper()
	item, published := api.Paths[strings.TrimPrefix(path, "/api")]
	listed := slices.Contains(profile.Routes, method+" "+path)
	documented := item[strings.ToLower(method)] != nil
	if published != want || listed != want || documented != want {
		t.Errorf("%s %s: want %t, profile=%t, OpenAPI=%t", method, path, want, listed, documented)
	}
}

func TestRejectStaleRoute(t *testing.T) {
	if _, err := openapi.Read("../..", []buildmanifest.Plugin{{Name: "absent", Routes: []string{"GET /unowned"}}}); err == nil || !strings.Contains(err.Error(), "unmatched plugin routes") {
		t.Fatalf("expected stale route failure, got %v", err)
	}
}

func checkReferenceContract(t *testing.T, sources []string, profile product, api productContract) {
	t.Helper()
	if !slices.Equal(profile.Parts["reference"], sources) {
		t.Fatalf("reference sources: want %v, got %v", sources, profile.Parts["reference"])
	}
	checkProductGET(t, profile, api, "/api/conversations/references/search", len(sources) > 0)
	checkProductGET(t, profile, api, "/mcp/sessions/{sessionId}/references/{refId}", slices.Contains(sources, "artifact"))
	checkReferenceFilters(t, api, slices.Contains(sources, "github"))
	schemas := at(api.Components, "schemas")
	references := at(schemas, "ConversationSubmitInput", "properties", "references")
	if len(sources) == 0 {
		if references != nil || schemas["ReferenceSearchResult"] != nil {
			t.Fatal("reference contract present without plugin")
		}
		return
	}
	if references == nil {
		t.Fatal("missing reference input")
	}
	var lanes, kinds []any
	var candidates []string
	if slices.Contains(sources, "conversation") {
		lanes = append(lanes, "conversation")
		kinds = append(kinds, "conversation")
		candidates = append(candidates, "ConversationReferenceCandidate")
	}
	if slices.Contains(sources, "github") {
		lanes = append(lanes, "github", "discussion")
		kinds = append(kinds, "github_issue", "github_pr", "github_discussion")
		candidates = append(candidates, "GitHubReferenceCandidate")
	}
	if slices.Contains(sources, "artifact") {
		lanes = append(lanes, "artifact")
		kinds = append(kinds, "artifact")
		candidates = append(candidates, "ArtifactReferenceCandidate")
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
	minimal, _ := reproducibleProduct(t, "../..", "profiles/minimal.yaml")
	picker := slices.Index(minimal.Plugins, "page-harness")
	if picker < 0 {
		t.Fatal("minimal must still include Page Harness")
	}
	core, api := reproducibleProduct(t, "../..", coreOnlyManifest)
	want := slices.Delete(minimal.Plugins, picker, picker+1)
	if len(core.Plugins) != 12 || !slices.Equal(core.Plugins, want) {
		t.Fatalf("expected the 12 plugins from minimal without Page Harness %v, got %v", want, core.Plugins)
	}
	checkWithoutPageHarness(t, core, api)
	checkMinimalComponents(t, api.Components)
}

func TestCorePluginsRequired(t *testing.T) {
	root := generatorFixture(t, coreOnlyManifest)
	core, err := buildmanifest.Read(root, coreOnlyManifest)
	if err != nil {
		t.Fatal(err)
	}
	// Pin the failing dependency independently of the manifests. A different
	// consumer could still reject the selection if this edge became optional.
	want := map[string]string{
		"storage":      `identity -> missing service "storage"`,
		"code-hosting": `conversation -> agent -> missing imported plugin "code-hosting"`,
		"identity":     `conversation -> agent -> missing imported plugin "identity"`,
		"usage":        `identity -> missing imported plugin "usage"`,
		"conversation": `agent-loop -> missing service "conversation"`,
		"agent":        `conversation -> missing imported plugin "agent"`,
		"agent-loop":   `preview -> missing service "agent-loop"`,
		"preview":      `http -> missing service "preview"`,
		"sandbox":      `agent-loop -> missing service "sandbox"`,
		"projects":     `conversation -> missing imported plugin "projects"`,
		"mcp":          `agent-loop -> sandbox -> missing service "mcp"`,
		"http":         "usage adapter needs http",
	}
	if len(core.Plugins) != len(want) {
		t.Fatalf("expected %d core plugins, got %v", len(want), core.Plugins)
	}
	for _, name := range core.Plugins {
		t.Run(name, func(t *testing.T) {
			without := core
			without.Plugins = withoutName(t, core.Plugins, name)
			err := run(root, writeSelection(t, root, without), false)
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

func withoutName(t *testing.T, names []string, name string) []string {
	t.Helper()
	i := slices.Index(names, name)
	if i < 0 {
		t.Fatalf("cannot remove %q from %v", name, names)
	}
	return slices.Concat(names[:i], names[i+1:])
}

func writeSelection(t *testing.T, root string, selection buildmanifest.Selection) string {
	t.Helper()
	data, err := yaml.Marshal(selection)
	if err != nil {
		t.Fatal(err)
	}
	const manifest = "selection.yaml"
	fixture(t, root, manifest, string(data))
	return manifest
}

// Run the real generator, including successful writes, outside the checkout.
func generatorFixture(t *testing.T, manifests ...string) string {
	t.Helper()
	root := t.TempDir()
	for _, file := range slices.Concat([]string{"go.mod", "go.sum", "architecture.json"}, manifests) {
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
	inventory, api := reproducibleProduct(t, "../..", "cmd/gen-plugins/testdata/without-page-harness.yaml")
	checkWithoutPageHarness(t, inventory, api)
	if !slices.Contains(inventory.Plugins, "web") || api.Paths["/"] == nil {
		t.Fatal("Web lost when excluding the picker")
	}
}

func checkWithoutPageHarness(t *testing.T, inventory product, api productContract) {
	t.Helper()
	checkOwnedRoutes(t, inventory, api)
	if slices.Contains(inventory.Plugins, "page-harness") {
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

func TestConversationOnlyReferences(t *testing.T) {
	profile, api := reproducibleProduct(t, "../..", "cmd/gen-plugins/testdata/web-without-artifact-with-reference.yaml")
	checkOwnedRoutes(t, profile, api)
	checkReferenceContract(t, []string{"conversation"}, profile, api)
}

func checkReferenceFilters(t *testing.T, api productContract, enabled bool) {
	t.Helper()
	for path, item := range api.Paths {
		if !strings.HasSuffix(path, "/references/search") {
			continue
		}
		params := at(item, "get")["parameters"].([]any)
		for _, name := range []string{"ReferenceStateQuery", "ReferenceKindQuery"} {
			has := slices.ContainsFunc(params, func(p any) bool { return p.(object)["$ref"] == "#/components/parameters/"+name })
			if has != enabled || (at(api.Components, "parameters", name) != nil) != enabled {
				t.Fatalf("%s: expected %s present=%t", path, name, enabled)
			}
		}
	}
}
