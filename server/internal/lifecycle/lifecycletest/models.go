package lifecycletest

import (
	"testing"

	"github.com/cocofhu/grasp/internal/clicatalog"
	modelcatalog "github.com/cocofhu/grasp/internal/modelconfig/api/catalog"

	credentialapi "github.com/cocofhu/grasp/internal/credential/api"
	"github.com/cocofhu/grasp/internal/credential/credentialtest"
	"github.com/cocofhu/grasp/internal/modelconfig"

	modelconfigapi "github.com/cocofhu/grasp/internal/modelconfig/api"
	"github.com/cocofhu/grasp/internal/modelconfig/api/modelrouting"
	"github.com/cocofhu/grasp/internal/modelconfig/modelconfigtest"
	"gorm.io/gorm"
)

// ModelConfigurationFixture saves the shared configuration in the provided database.
func ModelConfigurationFixture(t *testing.T, db *gorm.DB) (modelconfigapi.Connections, modelconfigapi.Configurations, credentialapi.CredentialView, modelrouting.Connection, modelrouting.Configuration) {
	t.Helper()
	credentialtest.SetKey(t)
	connections, configurations := modelcatalog.NewConnections(db), modelcatalog.NewConfigurations(db)
	key := credentialtest.CreateModelKey(t, NewCredentialService(db, modelconfig.DeleteConnectionsForCredential), "Saved model key")
	connection, err := connections.Create(modelconfigtest.CredentialConnection(key.ID))
	if err != nil {
		t.Fatal(err)
	}
	configuration, err := configurations.Create(modelrouting.Configuration{Name: "  OpenCode team  ", Backend: clicatalog.BackendOpenCode, Binding: modelrouting.Binding{Kind: modelrouting.BindingConnection, ConnectionID: connection.ID, ModelID: connection.Models[0].ID}})
	if err != nil {
		t.Fatal(err)
	}
	return connections, configurations, key, connection, configuration
}
