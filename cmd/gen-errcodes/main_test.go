package main

import (
	"testing"
	"testing/fstest"
)

func TestErrorCodeManifestIsCurrent(t *testing.T) {
	if err := generate("../..", "../../web/src/data/errorCodes.generated.json", true); err != nil {
		t.Fatal(err)
	}
}

func TestPluginErrorsRejectConflicts(t *testing.T) {
	for _, entry := range []string{"SomeError: other", "OtherError: some_error", "notExported: other", "Valid: Bad.Value", "Some: one\nSome: two"} {
		repo := fstest.MapFS{
			"plugins/example/errors.yaml": {Data: []byte("SomeError: some_error")},
			"plugins/other/errors.yaml":   {Data: []byte(entry)},
		}
		if _, err := declarations(repo); err == nil {
			t.Errorf("accepted %q", entry)
		}
	}
}
