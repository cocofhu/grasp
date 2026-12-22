package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/cocofhu/grasp/internal/buildmanifest"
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
			for owner, path := range map[string]string{"web": "/", "reference": "/conversations/{id}/references/search", "artifact": "/artifacts", "workspace-changes": "/conversations/{id}/changes", "conversation": "/conversations/{id}/messages"} {
				if _, ok := api.Paths[path]; ok != slices.Contains(profile.Plugins, owner) {
					t.Fatalf("unexpected %s availability %t", path, ok)
				}
			}
		})
	}
}
func TestRejectStaleRoute(t *testing.T) {
	p := product{}
	if err := p.project(object{"paths": object{}}, []buildmanifest.Plugin{{Name: "absent", Routes: []string{"GET /unowned"}}}); err == nil {
		t.Fatal("stale route was ignored")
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
