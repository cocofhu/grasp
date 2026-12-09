package buildmanifest

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"
)

func TestModulesJSONMergesTheSplitManifests(t *testing.T) {
	fsys := fstest.MapFS{
		"server/architecture.json":    {Data: []byte(`{"layers":["platform"],"seams":{}}`)},
		"server/modules/alpha.json":   {Data: []byte(`{"layer":"platform","deps":[]}`)},
		"server/modules/beta2.json":   {Data: []byte(`{"layer":"platform"}`)},
		"legacy/modules.json":         {Data: []byte(`{"modules":{"old":{}}}`)},
		"both/architecture.json":      {Data: []byte(`{}`)},
		"both/modules.json":           {Data: []byte(`{}`)},
		"stray/architecture.json":     {Data: []byte(`{}`)},
		"stray/modules/Bad-Name.json": {Data: []byte(`{}`)},
		"nested/architecture.json":    {Data: []byte(`{"modules":{}}`)},
	}
	data, err := ModulesJSON(fsys, "server")
	if err != nil {
		t.Fatal(err)
	}
	var got, want any
	_ = json.Unmarshal(data, &got)
	_ = json.Unmarshal([]byte(`{"layers":["platform"],"seams":{},"modules":{"alpha":{"layer":"platform","deps":[]},"beta2":{"layer":"platform"}}}`), &want)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("merged = %s", data)
	}
	if data, err := ModulesJSON(fsys, "legacy"); err != nil || !strings.Contains(string(data), `"old"`) {
		t.Fatalf("legacy layout = %s, %v", data, err)
	}
	for _, dir := range []string{"both", "stray", "nested", "absent"} {
		if _, err := ModulesJSON(fsys, dir); err == nil {
			t.Errorf("%s: expected an error", dir)
		}
	}
}

func TestRepositoryManifestHasNoLegacyFile(t *testing.T) {
	if _, err := os.Stat("../../" + LegacyModulesFile); err == nil {
		t.Fatalf("server/%s is no longer used; edit server/%s/<name>.json and server/%s", LegacyModulesFile, ModulesDir, ArchitectureFile)
	}
	if _, err := ModulesJSON(os.DirFS("../.."), "."); err != nil {
		t.Fatal(err)
	}
}
