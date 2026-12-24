package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/buildmanifest"
	"github.com/cocofhu/grasp/internal/openapi"
)

func TestProductsAreReproducibleAndTrimmed(t *testing.T) {
	for _, name := range []string{"full", "headless", "development", "minimal"} {
		t.Run(name, func(t *testing.T) {
			out := t.TempDir()
			emit := func() ([]byte, []byte) {
				if err := writeProduct("../..", "profiles/"+name+".yaml", out); err != nil {
					t.Fatal(err)
				}
				read := func(file string) []byte {
					data, err := os.ReadFile(filepath.Join(out, file))
					if err != nil {
						t.Fatal(err)
					}
					return data
				}
				return read("profile.json"), read("openapi.json")
			}
			inventory, contract := emit()
			next, again := emit()
			if !bytes.Equal(inventory, next) || !bytes.Equal(contract, again) {
				t.Fatal("repeated generation changed the output")
			}
			var profile product
			var api struct {
				Paths      map[string]json.RawMessage
				Components object
			}
			if err := json.Unmarshal(inventory, &profile); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(contract, &api); err != nil {
				t.Fatal(err)
			}
			checkReferenceContract(t, name, at(api.Components, "schemas"))
			for _, surface := range []string{"chat", "image", "demo", "artifacts"} {
				path := "/embed/sessions/{sessionId}/" + surface
				want := slices.Contains(profile.Plugins, "web") && (surface != "artifacts" || slices.Contains(profile.Plugins, "artifact"))
				raw, published := api.Paths[path]
				if published != want || slices.Contains(profile.Routes, "GET "+path) != want {
					t.Fatalf("wrong embed availability for %s", path)
				}
				if published {
					var item object
					if err := json.Unmarshal(raw, &item); err != nil || at(item, "get", "responses", "200") == nil {
						t.Fatalf("expected a successful Web response for %s: %v", path, err)
					}
				}
			}
			if !slices.Contains(profile.Plugins, "web") {
				for path := range api.Paths {
					if strings.Contains(path, "/embed-") {
						t.Fatalf("headless product advertises %s", path)
					}
				}
			}
			if name == "minimal" {
				checkMinimalComponents(t, api.Components)
			}
			for owner, path := range map[string]string{"web": "/", "page-harness": "/preview-pick.js", "reference": "/conversations/{id}/references/search", "artifact": "/artifacts", "workspace-changes": "/conversations/{id}/changes", "conversation": "/conversations/{id}/messages"} {
				if _, ok := api.Paths[path]; ok != slices.Contains(profile.Plugins, owner) {
					t.Fatalf("unexpected %s availability %t", path, ok)
				}
			}
		})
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

func TestPageHarnessCanBeOmittedWithWeb(t *testing.T) {
	out := t.TempDir()
	const profile = "cmd/gen-plugins/testdata/without-page-harness.yaml"
	if err := writeProduct("../..", profile, out); err != nil {
		t.Fatal(err)
	}
	var inventory product
	var api struct {
		Paths      map[string]json.RawMessage
		Components object
	}
	for file, dst := range map[string]any{"profile.json": &inventory, "openapi.json": &api} {
		data, err := os.ReadFile(filepath.Join(out, file))
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(data, dst); err != nil {
			t.Fatal(err)
		}
	}
	if slices.Contains(inventory.Plugins, "page-harness") || slices.Contains(inventory.Routes, "GET /preview-pick.js") || api.Paths["/preview-pick.js"] != nil {
		t.Fatal("excluded picker leaked into the product")
	}
	if at(api.Components, "responses", "PageBridgeScript") != nil {
		t.Fatal("orphaned Page Harness response definition")
	}
	if !slices.Contains(inventory.Plugins, "web") || api.Paths["/"] == nil || api.Paths["/preview/{sessionId}/{port}/{path}"] == nil {
		t.Fatal("Web or mounted preview lost when excluding the picker")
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
	for _, manifest := range []string{"profiles/full.yaml", "cmd/gen-plugins/testdata/web-without-artifact-with-reference.yaml"} {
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
		if (at(doc, "paths", path) != nil) != want || slices.Contains(profile.Routes, "GET "+path) != want {
			t.Fatalf("%s: artifact download availability should be %t", manifest, want)
		}
		if at(doc, "paths", "/conversations/{id}/references/search") == nil {
			t.Fatal("missing conversation reference search")
		}
	}
}
