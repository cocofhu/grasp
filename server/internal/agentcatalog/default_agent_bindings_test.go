package agentcatalog_test

import (
	"errors"
	"testing"

	"github.com/cocofhu/grasp/internal/agentcatalog"
	"github.com/cocofhu/grasp/internal/agentcatalog/agentcatalogtest"
	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"
	"github.com/cocofhu/grasp/internal/agentcatalog/api/profile"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/lifecycle/lifecycletest"
	"github.com/cocofhu/grasp/internal/modelconfig"
	modelconfigapi "github.com/cocofhu/grasp/internal/modelconfig/api"
	"github.com/cocofhu/grasp/internal/modelconfig/api/modelrouting"
	"github.com/cocofhu/grasp/internal/runtime"
)

func wireDefaultBindingServices(t *testing.T, shared *agentcatalog.Shared, agents *agentcatalog.Service, connections modelconfigapi.Connections, configurations modelconfigapi.Configurations) {
	t.Helper()
	resolve := func(binding *modelrouting.AgentBinding) (string, error) {
		if err := modelrouting.ValidateConfigurationReference(binding); err != nil {
			return "", err
		}
		cfg, err := configurations.Get(binding.ConfigurationID)
		if err != nil {
			return "", err
		}
		_, err = connections.ResolveConfiguration(string(cfg.Backend), *binding)
		return string(cfg.Backend), err
	}
	shared.SetModelResolver(resolve)
	agents.SetSharedAgent(shared)
	agents.SetModelConfigurationResolver(resolve)
	agents.SetModelBindingResolver(func(backend string, binding *modelrouting.AgentBinding) error {
		_, err := connections.ResolveConfiguration(backend, *binding)
		return err
	})
}

func TestExplicitDefaultInheritancePreservesLocalSelectionsAndZIP(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	connections, configurations, _, connection, defaultModel := lifecycletest.ModelConfigurationFixture(t, db)
	localModel, err := configurations.Create(modelrouting.Configuration{Name: "Local CodeBuddy", Backend: "codebuddy", Binding: modelrouting.Binding{Kind: "connection", ConnectionID: connection.ID, ModelID: connection.Models[0].ID}})
	if err != nil {
		t.Fatal(err)
	}
	shared, agents := agentcatalogtest.NewShared(t.TempDir()), agentcatalogtest.New(t.TempDir())
	wireDefaultBindingServices(t, shared, agents, connections, configurations)
	defaults := agentapi.SharedAgentConfig{AcpBackend: "cursor", ModelBinding: &modelrouting.AgentBinding{Kind: "configuration", ConfigurationID: defaultModel.ID}, Env: map[string]string{runtime.EnvCodeBuddyRegion: "public"}}
	if err := shared.Save(defaults); err != nil {
		t.Fatal(err)
	}
	if shared.Get().AcpBackend != "opencode" {
		t.Fatal("default CLI was not derived from its model")
	}
	local := agentapi.Agent{InheritModel: false, Name: "local", AcpBackend: "cursor", ModelBinding: &modelrouting.AgentBinding{Kind: "configuration", ConfigurationID: localModel.ID}, Env: map[string]string{runtime.EnvCodeBuddyRegion: "internal"}}
	if err := agents.Save(local); err != nil {
		t.Fatal(err)
	}
	local, _ = agents.Get(local.Name)
	if local.AcpBackend != "codebuddy" || agents.Effective(local).ModelBinding.ConfigurationID != localModel.ID {
		t.Fatal("explicit false did not preserve local selections or CLI was not derived")
	}
	local.InheritModel = true
	if err := agents.Save(local); err != nil {
		t.Fatal(err)
	}
	stored, _ := agents.Get(local.Name)
	effective := agents.Effective(stored)
	if effective.Env[runtime.EnvCodeBuddyRegion] != "public" || stored.Env[runtime.EnvCodeBuddyRegion] != "internal" {
		t.Fatal("inherited model did not use the default site or overwrote the local site")
	}
	if effective.AcpBackend != "opencode" || effective.ModelBinding.ConfigurationID != defaultModel.ID || effective.Layout.ConfigRoot != profile.DefaultConfigRootForBackend("opencode") {
		t.Fatal("explicit defaults did not determine the effective route")
	}
	if stored.AcpBackend != "codebuddy" || stored.ModelBinding.ConfigurationID != localModel.ID || stored.Layout.ConfigRoot != profile.DefaultConfigRootForBackend("codebuddy") {
		t.Fatal("inheritance overwrote local selections")
	}
	zip, err := agents.ExportZIP(local.Name)
	if err != nil {
		t.Fatal(err)
	}
	imported, err := agents.ImportZIP(zip, "imported", agentapi.ImportZIPCreate)
	if err != nil || !imported.InheritModel || imported.ModelBinding.ConfigurationID != localModel.ID {
		t.Fatalf("ZIP lost explicit inheritance/local selections: %v", err)
	}
	stored.InheritModel = false
	if err := agents.Save(stored); err != nil {
		t.Fatal(err)
	}
	stored, _ = agents.Get(local.Name)
	effective = agents.Effective(stored)
	if effective.Env[runtime.EnvCodeBuddyRegion] != "internal" {
		t.Fatal("turning inheritance off did not restore the local site")
	}
	if effective.AcpBackend != "codebuddy" || effective.Layout.ConfigRoot != profile.DefaultConfigRootForBackend("codebuddy") {
		t.Fatal("turning inheritance off did not restore local configuration")
	}
	defaults.ModelBinding = nil
	if err := shared.Save(defaults); err != nil {
		t.Fatal(err)
	}
	stored.InheritModel = true
	if err := agents.Save(stored); !errors.Is(err, profile.ErrInvalidAgent) {
		t.Fatal("missing default silently fell back to the local model")
	}
}

func TestSharedDefaultsValidateReferencesBeforeWriting(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	connections, configurations, key, _, configuration := lifecycletest.ModelConfigurationFixture(t, db)
	shared, agents := agentcatalogtest.NewShared(t.TempDir()), agentcatalogtest.New(t.TempDir())
	wireDefaultBindingServices(t, shared, agents, connections, configurations)
	valid := agentapi.SharedAgentConfig{ModelBinding: &modelrouting.AgentBinding{Kind: "configuration", ConfigurationID: configuration.ID}, Env: map[string]string{"FEATURE": "keep"}}
	if err := shared.Save(valid); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []*modelrouting.AgentBinding{{Kind: "inherit"}, {Kind: "configuration", ConfigurationID: "missing"}} {
		candidate := valid
		candidate.ModelBinding = invalid
		if err := shared.Save(candidate); !errors.Is(err, profile.ErrInvalidAgent) {
			t.Fatalf("invalid model accepted: %v", err)
		}
	}
	if err := lifecycletest.NewCredentialService(db, modelconfig.DeleteConnectionsForCredential).Revoke(key.ID); err != nil {
		t.Fatal(err)
	}
	if err := shared.Save(valid); !errors.Is(err, profile.ErrInvalidAgent) {
		t.Fatal("revoked default model credential accepted")
	}
	if shared.Get().ModelBinding.ConfigurationID != configuration.ID || shared.Get().Env["FEATURE"] != "keep" {
		t.Fatal("rejected changes partially rewrote defaults")
	}
}
