package agentcatalog_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/agent-loop/execution/selection"
	"github.com/cocofhu/grasp/plugins/agent/catalog/agentcatalogtest"
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/profile"
	credentialapi "github.com/cocofhu/grasp/plugins/agent/credentials/api"
	"github.com/cocofhu/grasp/plugins/agent/lifecycle/lifecycletest"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig"
	modelconfigapi "github.com/cocofhu/grasp/plugins/agent/modelconfig/api"
	modelcatalog "github.com/cocofhu/grasp/plugins/agent/modelconfig/api/catalog"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/api/modelrouting"
	"github.com/cocofhu/grasp/plugins/sandbox/runtime"
)

func TestAllModelConfigurationsPersistAcrossExportAndRestart(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	connections, configurations, _, connection, primary := lifecycletest.ModelConfigurationFixture(t, db)
	sharedRoot, agentRoot := t.TempDir(), t.TempDir()
	shared, agents := agentcatalogtest.NewShared(sharedRoot), agentcatalogtest.New(agentRoot)
	wireDefaultBindingServices(t, shared, agents, connections, configurations)
	ref := &modelrouting.AgentBinding{Kind: "configuration", ConfigurationID: primary.ID, AllConfigurations: true}
	name := "local-all"
	if err := agents.Save(agentapi.Agent{Name: name, AcpBackend: clicatalog.Backend(primary.Backend), ModelBinding: ref}); err != nil {
		t.Fatal(err)
	}
	archive, err := agents.ExportZIP(name)
	if err != nil {
		t.Fatal(err)
	}
	imported, err := agents.ImportZIP(archive, name+"-copy", agentapi.ImportZIPCreate)
	if err != nil || !reflect.DeepEqual(imported.ModelBinding, ref) {
		t.Fatalf("ZIP lost dynamic binding: %+v %v", imported.ModelBinding, err)
	}
	shared, agents = agentcatalogtest.NewShared(sharedRoot), agentcatalogtest.New(agentRoot)
	wireDefaultBindingServices(t, shared, agents, connections, configurations)
	for _, id := range []string{name, name + "-copy"} {
		agent, ok := agents.Get(id)
		if !ok || !reflect.DeepEqual(agents.Effective(agent).ModelBinding, ref) {
			t.Fatalf("saved Agent lost dynamic binding: %s", id)
		}
	}
	later, err := configurations.Create(modelrouting.Configuration{Name: "Later CodeBuddy", Backend: "codebuddy", Binding: modelrouting.Binding{Kind: "connection", ConnectionID: connection.ID, ModelID: connection.Models[0].ID}})
	if err != nil {
		t.Fatal(err)
	}
	local, _ := agents.Get(name)
	selected, err := selection.SelectConfiguration(modelcatalog.NewSelection(db), agents.Effective(local), later.ID)
	if err != nil || string(selected.AcpBackend) != string(later.Backend) || selected.ModelBinding.ConfigurationID != later.ID {
		t.Fatalf("later group not available: %+v %v", selected, err)
	}
}

func TestAllModelConfigurationsResolveLiveRoutesWithoutDefaultFallback(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	connections, configurations, _, _, primary := lifecycletest.ModelConfigurationFixture(t, db)
	agent := agentapi.Agent{Name: "all", AcpBackend: clicatalog.Backend(primary.Backend), ModelBinding: &modelrouting.AgentBinding{Kind: "configuration", ConfigurationID: primary.ID, AllConfigurations: true}}
	// The Agent exists before the second group and its own credentials are added.
	credentials := lifecycletest.NewCredentialService(db, modelconfig.DeleteConnectionsForCredential)
	key, err := credentials.Create(credentialapi.CredentialInput{Purpose: "tool_auth", ToolID: "cursor", Name: "Later Cursor", Value: "later-cursor-key"})
	if err != nil {
		t.Fatal(err)
	}
	later, err := configurations.Create(modelrouting.Configuration{Name: "Later Cursor", Backend: "cursor", Binding: modelrouting.Binding{Kind: "platform", CredentialID: key.ID, ModelID: "composer", AuxiliaryModelIDs: []string{"composer-fast"}}})
	if err != nil {
		t.Fatal(err)
	}
	resolve := func(backend string, binding *modelrouting.AgentBinding) (modelrouting.Resolved, error) {
		return connections.ResolveConfiguration(backend, *binding)
	}
	selected, err := selection.SelectConfiguration(modelcatalog.NewSelection(db), agent, later.ID)
	if err != nil || selected.AcpBackend != "cursor" || selected.ModelBinding.AllConfigurations {
		t.Fatalf("dynamic selection did not construct one concrete execution: %+v %v", selected, err)
	}
	env := map[string]string{}
	if err := runtime.ApplyModelBinding(env, string(selected.AcpBackend), selected.ModelBinding, resolve); err != nil {
		t.Fatal(err)
	}
	if env[runtime.EnvModelConfigurationID] != later.ID || env[runtime.EnvModelCredentialID] != key.ID || env[runtime.EnvACPBridgeModel] != "composer" {
		t.Fatalf("execution did not use the selected group's route: %v", env)
	}
	if agent.ModelBinding.ConfigurationID != primary.ID || !agent.ModelBinding.AllConfigurations || string(agent.AcpBackend) != string(primary.Backend) {
		t.Fatal("execution changed the Agent's default binding")
	}
	catalog := modelcatalog.NewSelection(db)
	cfg, model, _, backend, err := catalog.Accept(agent.ModelBinding, later.ID, "composer-fast", "")
	if err != nil || cfg != later.ID || model != "composer-fast" || backend != later.Backend {
		t.Fatalf("launch failed for later group: %s %s %s %v", cfg, model, backend, err)
	}
	if _, _, _, _, err := catalog.Accept(agent.ModelBinding, later.ID, "outside-model", ""); err == nil {
		t.Fatal("all groups expanded a group's own configured models")
	}
	if err := credentials.Revoke(key.ID); err != nil {
		t.Fatal(err)
	}
	if err := runtime.ApplyModelBinding(map[string]string{}, string(selected.AcpBackend), selected.ModelBinding, resolve); !errors.Is(err, modelconfigapi.ErrModelBindingInvalid) {
		t.Fatalf("dynamic mode bypassed revoked credentials: %v", err)
	}
	// An unrelated invalid group does not block saving/running the valid default.
	shared, agents := agentcatalogtest.NewShared(t.TempDir()), agentcatalogtest.New(t.TempDir())
	wireDefaultBindingServices(t, shared, agents, connections, configurations)
	if err := agents.Save(agent); err != nil {
		t.Fatal("unrelated revoked group blocked saving", err)
	}
	if err := runtime.ApplyModelBinding(map[string]string{}, string(agent.AcpBackend), agent.ModelBinding, resolve); err != nil {
		t.Fatal("unrelated revoked group blocked the default route", err)
	}
	later.State = "disabled"
	if _, err := configurations.Update(later.ID, later); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{later.ID, "never-configured"} {
		if _, err := selection.SelectConfiguration(modelcatalog.NewSelection(db), agent, id); err == nil {
			t.Fatalf("unavailable dynamic group was selectable: %s", id)
		}
		if _, _, _, _, err := catalog.Accept(agent.ModelBinding, id, "", ""); err == nil {
			t.Fatalf("Agent accepted unavailable dynamic group: %s", id)
		}
	}
	if err := configurations.Delete(primary.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := selection.SelectConfiguration(modelcatalog.NewSelection(db), agent, ""); err == nil {
		t.Fatal("missing default silently switched to another configured group")
	}
	if err := agents.Save(agent); !errors.Is(err, profile.ErrInvalidAgent) {
		t.Fatalf("saving a dynamic binding with a missing default succeeded: %v", err)
	}
}
