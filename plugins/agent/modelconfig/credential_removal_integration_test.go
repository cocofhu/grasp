package modelconfig_test

import (
	"errors"
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	credential "github.com/cocofhu/grasp/plugins/agent/credentials"
	credentialapi "github.com/cocofhu/grasp/plugins/agent/credentials/api"
	"github.com/cocofhu/grasp/plugins/agent/credentials/credentialtest"
	"github.com/cocofhu/grasp/plugins/agent/lifecycle/lifecycletest"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig"
	modelconfigapi "github.com/cocofhu/grasp/plugins/agent/modelconfig/api"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/api/modelrouting"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/modelconfigtest"
)

func TestRemoveDropsBoundConnectionsAndKeepsConfigurationsUnavailable(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	connections, configurations, key, connection, configuration := lifecycletest.ModelConfigurationFixture(t, db)
	credentials := lifecycletest.NewCredentialService(db, modelconfig.DeleteConnectionsForCredential)
	other := credentialtest.CreateModelKey(t, credentials, "Other account")
	otherConnection, err := connections.Create(modelconfigtest.CredentialConnection(other.ID))
	if err != nil {
		t.Fatal(err)
	}
	checkGitCredentialRemoval(t, credentials, connections, key.ID, connection.ID)
	if err := credentials.Clear(key.ID); err != nil {
		t.Fatal(err)
	}
	cleared, err := credentials.Get(key.ID)
	if err != nil || cleared.Configured || cleared.Name != key.Name {
		t.Fatalf("clear removed the account row: %+v %v", cleared, err)
	}
	if _, _, ok := credentials.ResolveSelectedValue(key.ID); ok {
		t.Fatal("cleared secret is still readable")
	}
	if _, err := connections.Get(connection.ID); err != nil {
		t.Fatal("clear removed a model connection", err)
	}
	if err := credentials.Remove(key.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := credentials.Get(key.ID); !errors.Is(err, credentialapi.ErrCredentialNotFound) {
		t.Fatalf("removed account still readable: %v", err)
	}
	rows, err := credentials.List()
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if row.ID == key.ID {
			t.Fatal("list still returns the removed account")
		}
	}
	if _, _, ok := credentials.ResolveSelectedValue(key.ID); ok {
		t.Fatal("removed secret is still readable")
	}
	var stored credentialtest.Record
	if err := db.First(&stored, "id = ?", key.ID).Error; !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("credential row remained: %+v %v", stored, err)
	}
	if _, err := connections.Get(connection.ID); !errors.Is(err, modelconfigapi.ErrModelConnectionNotFound) {
		t.Fatalf("bound connection remained: %v", err)
	}
	if got, err := connections.Get(otherConnection.ID); err != nil || got.CredentialID != other.ID {
		t.Fatalf("unrelated connection changed: %+v %v", got, err)
	}
	kept, err := configurations.Get(configuration.ID)
	if err != nil || kept.Name == "" {
		t.Fatal("model configuration was deleted", err)
	}
	resolved, err := connections.ResolveConfiguration("opencode", modelrouting.AgentBinding{Kind: "configuration", ConfigurationID: configuration.ID})
	if err == nil || resolved.Secret != "" {
		t.Fatalf("configuration did not fail closed: %+v %v", resolved, err)
	}
	if err := credentials.Remove(other.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := credentials.ResolveSelectedValue(other.ID); ok {
		t.Fatal("configured account secret remained readable")
	}
	if _, err := connections.Get(otherConnection.ID); !errors.Is(err, modelconfigapi.ErrModelConnectionNotFound) {
		t.Fatal("configured account connection remained", err)
	}
}

func checkGitCredentialRemoval(t *testing.T, credentials *credential.Service, connections modelconfigapi.Connections, keyID, connectionID string) {
	t.Helper()
	git, err := credentials.Create(credentialapi.CredentialInput{Purpose: "git", Provider: "github", Name: "GitHub", Value: "ghp-synthetic"})
	if err != nil {
		t.Fatal(err)
	}
	if err := credentials.Remove(git.ID); err != nil {
		t.Fatalf("git credential not removed: %v", err)
	}
	if _, err := credentials.Get(git.ID); !errors.Is(err, credentialapi.ErrCredentialNotFound) {
		t.Fatalf("removed git credential still readable: %v", err)
	}
	if got, err := connections.Get(connectionID); err != nil || got.CredentialID != keyID {
		t.Fatalf("removing a git credential changed a model connection: %+v %v", got, err)
	}
	if err := credentials.Remove(git.ID); !errors.Is(err, credentialapi.ErrCredentialNotFound) {
		t.Fatalf("second remove: %v", err)
	}
	if err := credentials.Remove("missing-account"); !errors.Is(err, credentialapi.ErrCredentialNotFound) {
		t.Fatalf("missing account: %v", err)
	}
}

func TestRemoveRollsBackWhenAccountDeleteFails(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	connections, _, key, connection, _ := lifecycletest.ModelConfigurationFixture(t, db)
	credentials := lifecycletest.NewCredentialService(db, modelconfig.DeleteConnectionsForCredential)
	const hook = "fail-model-api-account-delete"
	if err := db.Callback().Delete().Before("gorm:delete").Register(hook, func(tx *gorm.DB) {
		if tx.Statement != nil && (tx.Statement.Table == "credentials" || (tx.Statement.Schema != nil && tx.Statement.Schema.Table == "credentials")) {
			_ = tx.AddError(errors.New("forced account delete failure"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Callback().Delete().Remove(hook) })
	if err := credentials.Remove(key.ID); err == nil {
		t.Fatal("expected account deletion to fail")
	}
	if _, err := credentials.Get(key.ID); err != nil {
		t.Fatal("account was removed despite the failure", err)
	}
	if _, value, ok := credentials.ResolveSelectedValue(key.ID); !ok || value != "private-model-key" {
		t.Fatalf("secret changed after rollback: ok=%v value=%q", ok, value)
	}
	if got, err := connections.Get(connection.ID); err != nil || got.CredentialID != key.ID {
		t.Fatalf("connection was removed despite the failure: %+v %v", got, err)
	}
}
