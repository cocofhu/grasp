package modelconfigtest

import (
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/api/modelrouting"
)

// SaveConversationModelConfiguration adds the saved primary and auxiliary models used in Conversation tests.
func SaveConversationModelConfiguration(t *testing.T, db *gorm.DB) {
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
