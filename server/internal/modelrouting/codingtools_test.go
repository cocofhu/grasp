package modelrouting

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"testing"
)

func TestCodingToolCapabilitiesAreStable(t *testing.T) {
	// Snapshot the pre-generation API values, including ordered evidence,
	// empty protocols, optional fields, and the order of selectable sites.
	capabilities := Capabilities()
	sites := make([][]string, len(capabilities))
	for i, capability := range capabilities {
		sites[i] = PlatformSites(string(capability.ToolID))
	}
	data, err := json.Marshal([]any{capabilities, sites, PlatformSites("missing")})
	if err != nil {
		t.Fatal(err)
	}
	const baseline = "217d751f6eee9bf915aefa096c3d3dfeffe7abdcaddceb777b7ec964d82f38ed"
	if got := fmt.Sprintf("%x", sha256.Sum256(data)); got != baseline {
		t.Fatalf("coding tool capabilities or site order changed: %s\n%s", got, data)
	}
}
