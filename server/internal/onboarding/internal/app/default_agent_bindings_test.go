package app

import (
	"path/filepath"
	"testing"

	"github.com/cocofhu/grasp/internal/agentcatalog/agentcatalogtest"
	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"
	"github.com/cocofhu/grasp/internal/credential"
	credentialapi "github.com/cocofhu/grasp/internal/credential/api"
	"github.com/cocofhu/grasp/internal/credential/credentialtest"
	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/modelconfig"
	modelconfigapi "github.com/cocofhu/grasp/internal/modelconfig/api"
	"github.com/cocofhu/grasp/internal/modelrouting"
	"github.com/cocofhu/grasp/internal/nodereg"
	"github.com/cocofhu/grasp/internal/project"
	"github.com/cocofhu/grasp/internal/workflow"
	"github.com/cocofhu/grasp/internal/workflow/workflowtest"
	"gorm.io/gorm"
)

func TestBaselineReadinessResolvesInheritedModel(t *testing.T) {
	for _, set := range []string{"zh", "en"} {
		t.Run(set, func(t *testing.T) {
			db, connections, configurations, configuration := inheritedBaselineFixture(t)
			shared, agents := agentcatalogtest.NewShared(t.TempDir()), agentcatalogtest.New(t.TempDir())
			resolve := func(binding *modelrouting.Binding) (string, error) {
				if err := modelrouting.ValidateConfigurationReference(binding); err != nil {
					return "", err
				}
				cfg, err := configurations.Get(binding.ConfigurationID)
				if err != nil {
					return "", err
				}
				_, err = connections.Resolve(string(cfg.Backend), *binding)
				return string(cfg.Backend), err
			}
			shared.SetModelResolver(resolve)
			agents.SetSharedAgent(shared)
			agents.SetModelConfigurationResolver(resolve)
			agents.SetModelBindingResolver(func(backend string, binding *modelrouting.Binding) error {
				_, err := connections.Resolve(backend, *binding)
				return err
			})
			if err := shared.Save(agentapi.SharedAgentConfig{ModelBinding: &modelrouting.Binding{Kind: "configuration", ConfigurationID: configuration.ID}}); err != nil {
				t.Fatal(err)
			}
			for _, name := range canonicalOnboardingNames(set) {
				if err := agents.Save(agentapi.Agent{Name: name, InheritModel: true}); err != nil {
					t.Fatal(err)
				}
			}
			workflows := workflow.New(db, project.New(db, nil, nil), nil, nodereg.ValidateNodeTypes, workflowtest.NewRemoval(db).RemoveWorkflow)
			onboarding := NewService(agents, shared, workflows, workflows, NewModelSelection(configurations, connections.Resolve), nil)
			if err := onboarding.requireBaselineAgents(set); err != nil {
				t.Fatalf("inherited baseline roles rejected: %v", err)
			}
			if err := shared.Save(agentapi.SharedAgentConfig{}); err != nil {
				t.Fatal(err)
			}
			if err := onboarding.requireBaselineAgents(set); err == nil {
				t.Fatal("unconfigured inherited baseline roles accepted")
			}
		})
	}
}

func openOnboardingTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "svc.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = database.Close(db) })
	return db
}

func inheritedBaselineFixture(t *testing.T) (*gorm.DB, modelconfigapi.Connections, modelconfigapi.Configurations, modelrouting.Configuration) {
	t.Helper()
	db := openOnboardingTestDB(t)
	credentialtest.SetKey(t)
	connections, configurations := modelconfig.NewConnections(db), modelconfig.NewConfigurations(db)
	creds := credential.New(db, nil)
	key, err := creds.Create(credentialapi.CredentialInput{Purpose: "model_api", Issuer: "deepseek", Name: "Saved model key", Value: "private-model-key"})
	if err != nil {
		t.Fatal(err)
	}
	connection, err := connections.Create(modelrouting.Connection{
		Name: "DeepSeek team", ProviderID: "deepseek", Protocol: modelrouting.ProtocolChat,
		BaseURL: "https://api.deepseek.com/v1/", CredentialID: key.ID,
		Models: []modelrouting.Model{{ID: "vendor/model-with/slashes", Input: []string{"text"}, ContextWindow: 128000, MaxTokens: 8192}},
	})
	if err != nil {
		t.Fatal(err)
	}
	configuration, err := configurations.Create(modelrouting.Configuration{
		Name: "  OpenCode team  ", Backend: "opencode",
		Binding: modelrouting.Binding{Kind: "connection", ConnectionID: connection.ID, ModelID: connection.Models[0].ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	return db, connections, configurations, configuration
}
