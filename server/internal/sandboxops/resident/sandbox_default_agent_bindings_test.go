package resident

import (
	"context"
	"testing"

	"github.com/cocofhu/grasp/internal/agentcatalog"
	"github.com/cocofhu/grasp/internal/agentcatalog/agentcatalogtest"
	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"
	"github.com/cocofhu/grasp/internal/modelrouting"
)

func TestInheritedDefaultsChangesBlockLongLivedSandbox(t *testing.T) {
	for _, change := range []string{"model", "missing model"} {
		t.Run(change, func(t *testing.T) {
			assertInheritedDefaultsBlockResident(t, change)
		})
	}
}

func assertInheritedDefaultsBlockResident(t *testing.T, change string) {
	t.Helper()
	s, row, connections, configurations, _, connection, configuration := boundSandboxFixture(t, true)
	shared := agentcatalogtest.NewShared(t.TempDir())
	resolve := func(binding *modelrouting.Binding) (string, error) {
		cfg, err := configurations.Get(binding.ConfigurationID)
		if err != nil {
			return "", err
		}
		_, err = connections.Resolve(string(cfg.Backend), *binding)
		return string(cfg.Backend), err
	}
	shared.SetModelResolver(resolve)
	defaults := agentapi.SharedAgentConfig{ModelBinding: &modelrouting.Binding{Kind: "configuration", ConfigurationID: configuration.ID}}
	if err := shared.Save(defaults); err != nil {
		t.Fatal(err)
	}
	s.SetSharedAgent(shared)
	s.skills.SetSharedAgent(shared)
	agent, _ := s.skills.Get(row.Profile)
	localModel, err := configurations.Create(modelrouting.Configuration{Name: "Local CLI", Backend: "codebuddy", Binding: modelrouting.Binding{Kind: "connection", ConnectionID: connection.ID, ModelID: connection.Models[0].ID}})
	if err != nil {
		t.Fatal(err)
	}
	agent.AcpBackend = "codebuddy"
	agent.ModelBinding = &modelrouting.Binding{Kind: "configuration", ConfigurationID: localModel.ID}
	agent.Layout.ConfigRoot = agentcatalog.DefaultConfigRootForBackend("codebuddy")
	agent.InheritModel = true
	if err := s.skills.Save(agent); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.ChatWithTimeout(context.Background(), row.ID, "unchanged defaults", nil, 0, nil, nil); err != nil {
		t.Fatalf("unchanged defaults blocked: %v", err)
	}
	s.teardownLive(row.ID)
	if _, _, err := s.ChatWithTimeout(context.Background(), row.ID, "reconnect inherited defaults", nil, 0, nil, nil); err != nil {
		t.Fatalf("inherited defaults failed after a cold reconnect: %v", err)
	}
	if s.live[row.ID].sb.ConfigRoot != agentcatalog.DefaultConfigRootForBackend("opencode") {
		t.Fatal("cold reconnect restored the inactive local CLI config directory")
	}
	switch change {
	case "model":
		other, err := configurations.Create(modelrouting.Configuration{Name: "Another model", Backend: "opencode", Binding: modelrouting.Binding{Kind: "connection", ConnectionID: connection.ID, ModelID: connection.Models[0].ID}})
		if err != nil {
			t.Fatal(err)
		}
		defaults.ModelBinding = &modelrouting.Binding{Kind: "configuration", ConfigurationID: other.ID}
	case "missing model":
		defaults.ModelBinding = nil
	}
	if err := shared.Save(defaults); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.ChatWithTimeout(context.Background(), row.ID, "must reopen", nil, 0, nil, nil); err == nil {
		t.Fatal("a new turn ignored changed inherited defaults")
	}
}
