package models_test

import (
	"testing"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/serverschema"
)

func TestAllModels(t *testing.T) {
	ms := serverschema.Tables()
	if len(ms) < 10 {
		t.Fatalf("AllModels=%d", len(ms))
	}
	foundNotifRead := false
	foundNotifBaseline := false
	for _, m := range ms {
		if _, ok := m.(*models.NotificationRead); ok {
			foundNotifRead = true
		}
		if _, ok := m.(*models.NotificationBaseline); ok {
			foundNotifBaseline = true
		}
	}
	if !foundNotifRead {
		t.Fatal("AllModels missing NotificationRead")
	}
	if !foundNotifBaseline {
		t.Fatal("AllModels missing NotificationBaseline")
	}
}
