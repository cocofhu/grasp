package clicatalog

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"testing"
)

func TestCodingToolModelListsAreStable(t *testing.T) {
	// Capture generated catalog values, site lists, row order, efforts and speed tiers.
	data, err := json.Marshal([]any{catalog, siteCatalog})
	if err != nil {
		t.Fatal(err)
	}
	const baseline = "c4b7163bb9900a62d3afa3f5710ba5fa40569279ed136181b9184f92a35a1082"
	if got := fmt.Sprintf("%x", sha256.Sum256(data)); got != baseline {
		t.Fatalf("coding tool model lists changed: %s", got)
	}
}
