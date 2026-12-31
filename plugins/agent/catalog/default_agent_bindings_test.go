package agentcatalog_test

import (
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	agentcatalog "github.com/cocofhu/grasp/plugins/agent/catalog"
	"github.com/cocofhu/grasp/plugins/agent/catalog/agentcatalogtest"
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	"github.com/cocofhu/grasp/plugins/agent/lifecycle/lifecycletest"
	modelconfigapi "github.com/cocofhu/grasp/plugins/agent/modelconfig/api"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/api/modelrouting"
	"github.com/cocofhu/grasp/plugins/sandbox/runtime"
)

func newDefaultBindingCatalog(root string, connections modelconfigapi.Connections, configurations modelconfigapi.Configurations) *agentcatalog.Service {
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
	return agentcatalogtest.NewWithOptions(root, agentcatalog.Options{
		ResolveModelConfiguration: resolve,
		ValidateModelBinding: func(backend string, binding *modelrouting.AgentBinding) error {
			_, err := connections.ResolveConfiguration(backend, *binding)
			return err
		},
	})
}

func TestAgentBindingPreservesRegion(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	connections, configurations, _, connection, _ := lifecycletest.ModelConfigurationFixture(t, db)
	local, err := configurations.Create(modelrouting.Configuration{Name: "Local CodeBuddy", Backend: "codebuddy", Binding: modelrouting.Binding{Kind: "connection", ConnectionID: connection.ID, ModelID: connection.Models[0].ID}})
	if err != nil {
		t.Fatal(err)
	}
	agents := newDefaultBindingCatalog(t.TempDir(), connections, configurations)
	if err := agents.Save(agentapi.Agent{Name: "local", AcpBackend: "cursor", ModelBinding: modelrouting.ConfigurationReference(local.ID), Env: map[string]string{runtime.EnvCodeBuddyRegion: "internal"}}); err != nil {
		t.Fatal(err)
	}
	agent, ok := agents.Get("local")
	if !ok || agent.AcpBackend != "codebuddy" || agent.ModelBinding == nil || agent.ModelBinding.ConfigurationID != local.ID || agent.Env[runtime.EnvCodeBuddyRegion] != "internal" {
		t.Fatalf("unexpected configuration: %+v", agent)
	}
}
