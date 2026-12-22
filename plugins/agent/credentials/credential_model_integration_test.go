package credential_test

import (
	"testing"

	credentialapi "github.com/cocofhu/grasp/plugins/agent/credentials/api"
	"github.com/cocofhu/grasp/plugins/agent/credentials/credentialtest"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/agent/lifecycle/lifecycletest"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig"
	modelcatalog "github.com/cocofhu/grasp/plugins/agent/modelconfig/api/catalog"
)

func TestCustomIssuerNamesDoNotSelectLegacyCredentialBehavior(t *testing.T) {
	credentialtest.SetKey(t)
	db := databasetest.TemporarySQLite(t)
	service := lifecycletest.NewCredentialService(db, modelconfig.DeleteConnectionsForCredential)
	for _, issuer := range []string{"codex", "opencode", "deepseek_harness", "团队模型网关"} {
		created, err := service.Create(credentialapi.CredentialInput{
			Purpose: "model_api", Provider: "custom", Issuer: issuer,
			Name: issuer, Value: "sk-custom-test",
		})
		if err != nil {
			t.Fatalf("custom issuer %q was treated as a tool login: %v", issuer, err)
		}
		loaded, err := service.Get(created.ID)
		if err != nil || loaded.Provider != "custom" || loaded.Issuer != issuer || loaded.EnvKey != "" || loaded.Purpose != "model_api" {
			t.Fatalf("custom issuer was not preserved as metadata: %+v %v", loaded, err)
		}
		updated, err := service.Update(created.ID, credentialapi.CredentialInput{Value: "sk-rotated-custom-test"})
		if err != nil {
			t.Fatalf("custom issuer %q prevented key rotation: %v", issuer, err)
		}
		if updated.Provider != "custom" || updated.Issuer != issuer || updated.EnvKey != "" {
			t.Fatalf("rotation changed the provider identity: %+v", updated)
		}
	}
	connections := modelcatalog.NewConnections(db)
	rows, err := connections.List()
	if err != nil || len(rows) != 0 {
		t.Fatalf("custom issuer names created legacy tool connections: %d %v", len(rows), err)
	}
}
