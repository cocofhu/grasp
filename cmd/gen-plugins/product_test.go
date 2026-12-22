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
			var api struct{ Paths map[string]json.RawMessage }
			if err := json.Unmarshal(inventory, &profile); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(contract, &api); err != nil {
				t.Fatal(err)
			}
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
