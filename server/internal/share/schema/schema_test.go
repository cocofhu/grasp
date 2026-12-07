package schema_test

import (
	"testing"

	"github.com/cocofhu/grasp/internal/serverschema"
	"github.com/cocofhu/grasp/internal/share/compatrows"
)

func TestAllModelsIncludesGateShare(t *testing.T) {
	foundShare := false
	foundNonce := false
	foundTicket := false
	for _, m := range serverschema.Tables() {
		if _, ok := m.(*compatrows.GateShareLink); ok {
			foundShare = true
		}
		if _, ok := m.(*compatrows.GateShareNonce); ok {
			foundNonce = true
		}
		if _, ok := m.(*compatrows.GateSharePreviewTicket); ok {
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
