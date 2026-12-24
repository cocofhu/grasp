package lifecycletest

import (
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	credentialapi "github.com/cocofhu/grasp/plugins/agent/credentials/api"
	"github.com/cocofhu/grasp/plugins/agent/credentials/credentialtest"
	"github.com/cocofhu/grasp/plugins/agent/lifecycle"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig"
	modelconfigapi "github.com/cocofhu/grasp/plugins/agent/modelconfig/api"
	modelcatalog "github.com/cocofhu/grasp/plugins/agent/modelconfig/api/catalog"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/api/modelrouting"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/modelconfigtest"
)

// NewConnections binds validation and writes to the same work unit as the server.
func NewConnections(db *gorm.DB) modelconfigapi.Connections {
	return modelcatalog.NewConnections(db, lifecycle.NewConnectionWriter(db))
}

// ModelConfigurationFixture saves the shared configuration in the provided database.
func ModelConfigurationFixture(t *testing.T, db *gorm.DB) (modelconfigapi.Connections, modelconfigapi.Configurations, credentialapi.CredentialView, modelrouting.Connection, modelrouting.Configuration) {
	t.Helper()
	credentialtest.SetKey(t)
	connections, configurations := NewConnections(db), modelcatalog.NewConfigurations(db)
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
