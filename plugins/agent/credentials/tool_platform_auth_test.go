package credential_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	credentialapi "github.com/cocofhu/grasp/plugins/agent/credentials/api"
	"github.com/cocofhu/grasp/plugins/agent/credentials/api/envauth"
	"github.com/cocofhu/grasp/plugins/agent/credentials/credentialtest"
	"github.com/cocofhu/grasp/plugins/agent/lifecycle/lifecycletest"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig"
	modelcatalog "github.com/cocofhu/grasp/plugins/agent/modelconfig/api/catalog"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/api/modelrouting"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/modelconfigtest"
)

func TestOfficialToolAuthorizationLifecycleAndIsolation(t *testing.T) {
	for _, test := range []toolAuthCase{
		{"opencode", envauth.EnvOpenCodeAPIKey, "opencode/kimi-k3"},
		{"deepseek_harness", envauth.EnvDeepSeekAPIKey, "deepseek-flash"},
		{"kimi_code", envauth.EnvKimiCodeAPIKey, "k3.1-pro"},
	} {
		t.Run(test.tool, func(t *testing.T) {
			checkToolAccountLifecycle(t, test)
		})
	}
}

type toolAuthCase struct{ tool, env, model string }

func checkToolAccountLifecycle(t *testing.T, test toolAuthCase) {
	t.Helper()
	credentialtest.SetKey(t)
	db := databasetest.TemporarySQLite(t)
	credentials, connections, configurations := lifecycletest.NewCredentialService(db, modelconfig.DeleteConnectionsForCredential), lifecycletest.NewConnections(db), modelcatalog.NewConfigurations(db)
	key, err := credentials.Create(credentialapi.CredentialInput{Purpose: "tool_auth", ToolID: test.tool, Name: "Official account", Value: "official-test-key"})
	if err != nil || key.Provider != test.tool || key.Issuer != test.tool || key.EnvKey != test.env || key.SecretKind != "api_key" || key.SecretRevision != 1 {
		t.Fatalf("official credential schema: %+v %v", key, err)
	}
	if _, err := connections.Create(modelconfigtest.CredentialConnection(key.ID)); err == nil {
		t.Fatal("tool account was accepted as a generic API key")
	}
	config, err := configurations.Create(modelrouting.Configuration{Name: "Official model", Backend: clicatalog.Backend(test.tool), Binding: modelrouting.Binding{Kind: "platform", CredentialID: key.ID, ModelID: test.model}})
	if err != nil {
		t.Fatal(err)
	}
	ref := modelrouting.AgentBinding{Kind: "configuration", ConfigurationID: config.ID}
	assertResolve := func(secret string, revision uint64) {
		t.Helper()
		resolved, err := connections.ResolveConfiguration(test.tool, ref)
		if err != nil || resolved.Connection != nil || resolved.Binding.Kind != "platform" || resolved.Secret != secret || resolved.SecretRevision != revision {
			t.Fatalf("official configuration resolved incorrectly: %+v %v", resolved, err)
		}
	}
	assertResolve("official-test-key", 1)
	if _, err := connections.Resolve("cursor", modelrouting.Binding{Kind: "platform", CredentialID: key.ID}); err == nil {
		t.Fatal("tool authorization crossed coding tools")
	}
	if _, err := credentials.Update(key.ID, credentialapi.CredentialInput{Name: "Renamed account", Value: "rotated-test-key"}); err != nil {
		t.Fatal(err)
	}
	assertResolve("rotated-test-key", 2)
	items, err := credentials.List()
	encoded, _ := json.Marshal(items)
	if err != nil || len(items) != 1 || items[0].Name != "Renamed account" || strings.Contains(string(encoded), "test-key") {
		t.Fatalf("credential DTO lost or exposed secret: %s %v", encoded, err)
	}
	if refs := credentials.ResolveReferences(); len(refs) != 1 || refs["credential:"+key.ID] != "rotated-test-key" {
		t.Fatal("tool credentials were injected without an explicit binding")
	}
	if err := credentials.Clear(key.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := connections.ResolveConfiguration(test.tool, ref); err == nil {
		t.Fatal("cleared official credential resolved")
	}
	if _, err := credentials.Update(key.ID, credentialapi.CredentialInput{Value: "restored-test-key"}); err != nil {
		t.Fatal(err)
	}
	if err := credentials.Revoke(key.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := connections.ResolveConfiguration(test.tool, ref); err == nil {
		t.Fatal("revoked official credential resolved")
	}
	var count int64
	if err := db.Model(&modelconfigtest.Connection{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("tool authorization created a generic connection: %d %v", count, err)
	}
}
