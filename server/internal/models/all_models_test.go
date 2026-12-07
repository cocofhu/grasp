package models_test

import (
	"testing"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/serverschema"
)

func TestAllModelsAndComposite(t *testing.T) {
	ms := serverschema.Tables()
	if len(ms) < 10 {
		t.Fatalf("AllModels=%d", len(ms))
	}
	foundShare := false
	foundNonce := false
	foundTicket := false
	foundNotifRead := false
	foundNotifBaseline := false
	for _, m := range ms {
		if _, ok := m.(*models.GateShareLink); ok {
			foundShare = true
		}
		if _, ok := m.(*models.GateShareNonce); ok {
			foundNonce = true
		}
		if _, ok := m.(*models.GateSharePreviewTicket); ok {
			foundTicket = true
		}
		if _, ok := m.(*models.NotificationRead); ok {
			foundNotifRead = true
		}
		if _, ok := m.(*models.NotificationBaseline); ok {
			foundNotifBaseline = true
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
	if !foundNotifRead {
		t.Fatal("AllModels missing NotificationRead")
	}
	if !foundNotifBaseline {
		t.Fatal("AllModels missing NotificationBaseline")
	}
	if models.IsCompositeText("x") || !models.IsCompositeText(map[string]any{"text": "hi"}) {
		t.Fatal("IsCompositeText")
	}
	if !models.IsCompositeText(map[string]any{"images": []any{}}) {
		t.Fatal("images only")
	}
	if models.VarDisplayText(nil) != "" || models.VarDisplayText("a") != "a" {
		t.Fatal("VarDisplayText")
	}
	if models.VarDisplayText(map[string]any{"text": "t", "images": []any{}}) != "t" {
		t.Fatal("composite display")
	}
}
