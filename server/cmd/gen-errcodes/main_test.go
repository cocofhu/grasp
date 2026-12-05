package main

import "testing"

func TestErrorCodeManifestIsCurrent(t *testing.T) {
	if err := generate("../../../web/src/data/errorCodes.generated.json", true); err != nil {
		t.Fatal(err)
	}
}
