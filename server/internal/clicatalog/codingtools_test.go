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
	const baseline = "f3454f14261fbd5f07c46d7bc2892b98b8698c2dbb6040ee5b1391203dbf59ab"
	if got := fmt.Sprintf("%x", sha256.Sum256(data)); got != baseline {
		t.Fatalf("coding tool model lists changed: %s", got)
	}
}
