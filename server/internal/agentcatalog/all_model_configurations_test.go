package agentcatalog_test

import (
	"errors"
	"reflect"
	"testing"

	credentialapi "github.com/cocofhu/grasp/internal/credential/api"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/lifecycle/lifecycletest"
	"github.com/cocofhu/grasp/internal/visitmodel"

	"github.com/cocofhu/grasp/internal/agentcatalog"
	"github.com/cocofhu/grasp/internal/agentcatalog/agentcatalogtest"
	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"

	"github.com/cocofhu/grasp/internal/modelconfig"
	modelconfigapi "github.com/cocofhu/grasp/internal/modelconfig/api"
	"github.com/cocofhu/grasp/internal/modelrouting"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/runtime"
)

func TestAllModelConfigurationsPersistAndFollowSharedInheritance(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	connections, configurations, _, connection, primary := lifecycletest.ModelConfigurationFixture(t, db)
	sharedRoot, agentRoot := t.TempDir(), t.TempDir()
	shared, agents := agentcatalogtest.NewShared(sharedRoot), agentcatalogtest.New(agentRoot)
	wireDefaultBindingServices(t, shared, agents, connections, configurations)
	ref := &modelrouting.Binding{Kind: "configuration", ConfigurationID: primary.ID, AllConfigurations: true}
	if err := shared.Save(agentapi.SharedAgentConfig{ModelBinding: ref}); err != nil {
		t.Fatal(err)
	}
	for _, inherited := range []bool{false, true} {
		name := "local-all"
		if inherited {
			name = "inherited-all"
		}
		if err := agents.Save(agentapi.Agent{Name: name, AcpBackend: modelrouting.Backend(primary.Backend), InheritModel: inherited, ModelBinding: ref}); err != nil {
			t.Fatal(err)
		}
		archive, err := agents.ExportZIP(name)
		if err != nil {
			t.Fatal(err)
		}
		copy, err := agents.ImportZIP(archive, name+"-copy", agentapi.ImportZIPCreate)
		if err != nil || !reflect.DeepEqual(copy.ModelBinding, ref) || copy.InheritModel != inherited {
			t.Fatalf("ZIP lost dynamic binding: %+v %v", copy.ModelBinding, err)
		}
	}
	// Re-open both services to prove this is persisted, not an in-memory expansion.
	shared, agents = agentcatalogtest.NewShared(sharedRoot), agentcatalogtest.New(agentRoot)
	wireDefaultBindingServices(t, shared, agents, connections, configurations)
	if !reflect.DeepEqual(shared.Get().ModelBinding, ref) {
		t.Fatal("shared config lost allConfigurations on disk")
	}
	for _, name := range []string{"local-all", "inherited-all"} {
		agent, ok := agents.Get(name)
		if !ok || !reflect.DeepEqual(agents.Effective(agent).ModelBinding, ref) {
			t.Fatalf("saved Agent lost dynamic model inheritance: %s", name)
		}
	}
	later, err := configurations.Create(modelrouting.Configuration{Name: "Later CodeBuddy", Backend: "codebuddy", Binding: modelrouting.Binding{Kind: "connection", ConnectionID: connection.ID, ModelID: connection.Models[0].ID}})
	if err != nil {
		t.Fatal(err)
	}
	inherited, _ := agents.Get("inherited-all")
	selected, err := visitmodel.SelectConfiguration(db, agents.Effective(inherited), later.ID)
	if err != nil || string(selected.AcpBackend) != string(later.Backend) || selected.ModelBinding.ConfigurationID != later.ID {
		t.Fatalf("later group not available through inherited defaults: %+v %v", selected, err)
	}
	// Editing the shared option takes effect for inheriting Agents only.
	if err := shared.Save(agentapi.SharedAgentConfig{ModelBinding: modelrouting.ConfigurationReference(primary.ID)}); err != nil {
		t.Fatal(err)
	}
	if _, err := visitmodel.SelectConfiguration(db, agents.Effective(inherited), later.ID); err == nil {
		t.Fatal("inherited Agent retained all groups after shared option was cleared")
	}
	local, _ := agents.Get("local-all")
	if _, err := visitmodel.SelectConfiguration(db, agents.Effective(local), later.ID); err != nil {
		t.Fatal("shared edit changed an explicit local binding", err)
	}
}

func TestAllModelConfigurationsResolveLiveRoutesWithoutDefaultFallback(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	connections, configurations, _, _, primary := lifecycletest.ModelConfigurationFixture(t, db)
	agent := agentapi.Agent{Name: "all", AcpBackend: modelrouting.Backend(primary.Backend), ModelBinding: &modelrouting.Binding{Kind: "configuration", ConfigurationID: primary.ID, AllConfigurations: true}}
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
	resolve := func(backend string, binding *modelrouting.Binding) (modelrouting.Resolved, error) {
		return connections.Resolve(backend, *binding)
	}
	selected, err := visitmodel.SelectConfiguration(db, agent, later.ID)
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
	if err := db.Create(&models.ReactConversation{RunID: "all-run", NodeID: "all-node", Iteration: 1}).Error; err != nil {
		t.Fatal(err)
	}
	auxiliary, empty := "composer-fast", ""
	choice, err := visitmodel.New(db).Set(agent, "all-run", "all-node", 1, &later.ID, &auxiliary, &empty, nil)
	if err != nil || choice.CurrentConfigurationID != later.ID || choice.CurrentModelID != auxiliary || string(choice.Backend) != string(later.Backend) {
		t.Fatalf("workflow visit cannot use a later dynamic group: %+v %v", choice, err)
	}
	invalid := "outside-model"
	if _, err := visitmodel.New(db).Set(agent, "all-run", "all-node", 1, &later.ID, &invalid, nil, nil); err == nil {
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
	if err := shared.Save(agentapi.SharedAgentConfig{ModelBinding: agent.ModelBinding}); err != nil {
		t.Fatal("unrelated revoked group blocked shared defaults", err)
	}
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
		if _, err := visitmodel.SelectConfiguration(db, agent, id); err == nil {
			t.Fatalf("unavailable dynamic group was selectable: %s", id)
		}
		if _, err := visitmodel.New(db).Set(agent, "all-run", "all-node", 1, &id, &empty, nil, nil); err == nil {
			t.Fatalf("workflow accepted unavailable dynamic group: %s", id)
		}
	}
	stored, err := visitmodel.New(db).Get("all-run", "all-node", 1)
	if err != nil || stored.CurrentConfigurationID != choice.CurrentConfigurationID || stored.CurrentModelID != choice.CurrentModelID {
		t.Fatalf("rejected dynamic selection changed visit choice: %+v %v", stored, err)
	}
	if err := configurations.Delete(primary.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := visitmodel.SelectConfiguration(db, agent, ""); err == nil {
		t.Fatal("missing default silently switched to another configured group")
	}
	if err := agents.Save(agent); !errors.Is(err, agentcatalog.ErrInvalidAgent) {
		t.Fatalf("saving a dynamic binding with a missing default succeeded: %v", err)
	}
}
