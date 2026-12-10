package schema_test

import (
	"testing"

	"github.com/cocofhu/grasp/internal/serverschema"
	sharestore "github.com/cocofhu/grasp/internal/share/internal/store"
)

func TestAllModelsIncludesGateShare(t *testing.T) {
	foundShare := false
	foundNonce := false
	foundTicket := false
	for _, m := range serverschema.Tables() {
		if _, ok := m.(*sharestore.GateShareLink); ok {
			foundShare = true
		}
		if _, ok := m.(*sharestore.GateShareNonce); ok {
			foundNonce = true
		}
		if _, ok := m.(*sharestore.GateSharePreviewTicket); ok {
			foundTicket = true
		}
	}
	if !foundShare {
		t.Fatal("AllModels missing GateShareLink")
	}
	if !foundNonce {
		t.Fatal("AllModels missing GateShareNonce")
	}
	if !foundTicket {
		t.Fatal("AllModels missing GateSharePreviewTicket")
	}
}
