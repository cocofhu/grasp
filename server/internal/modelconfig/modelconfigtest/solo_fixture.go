package modelconfigtest

import (
	"testing"

	"github.com/cocofhu/grasp/internal/clicatalog"
	"github.com/cocofhu/grasp/internal/modelconfig/api/modelrouting"
	"gorm.io/gorm"
)

// SaveSoloModelConfiguration adds the saved primary and auxiliary models used in Solo tests.
func SaveSoloModelConfiguration(t *testing.T, db *gorm.DB) {
	t.Helper()
	row := Configuration{
		ID: "sandbox-fixture", Name: "Fixture", Backend: clicatalog.BackendCursor, State: modelrouting.RoutingActive,
		Binding: modelrouting.Binding{
			Kind: modelrouting.BindingPlatform, CredentialID: "k", ModelID: "primary",
			AuxiliaryModelIDs: []string{"aux", "aux2"},
		},
	}
	if err := db.Save(&row).Error; err != nil {
		t.Fatal(err)
	}
}
