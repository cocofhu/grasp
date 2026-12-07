package clicatalog

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"testing"
)

func TestCodingToolModelListsAreStable(t *testing.T) {
	// Capture all catalog values and by-site lists from the hand-written
	// tables, including the row order, aliases, efforts and speed tiers.
	data, err := json.Marshal([]any{catalog, siteCatalog})
	if err != nil {
		t.Fatal(err)
	}
	const baseline = "007f2160ccbbdf9f9fee175b95800dc096cb8ec7d4a8a41bce96c5f3456a00c4"
	if got := fmt.Sprintf("%x", sha256.Sum256(data)); got != baseline {
		t.Fatalf("coding tool model lists changed: %s", got)
	}
}
