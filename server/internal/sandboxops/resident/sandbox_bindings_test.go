package resident

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/credential"
	credentialapi "github.com/cocofhu/grasp/internal/credential/api"
	"github.com/cocofhu/grasp/internal/credential/credentialtest"
	"github.com/cocofhu/grasp/internal/modelconfig"
	modelconfigapi "github.com/cocofhu/grasp/internal/modelconfig/api"
	"github.com/cocofhu/grasp/internal/modelrouting"
	"github.com/cocofhu/grasp/internal/models"
	projectapi "github.com/cocofhu/grasp/internal/project/api"
	"github.com/cocofhu/grasp/internal/runtime"
)

func boundSandboxFixture(t *testing.T, git bool) (*SandboxService, *models.Sandbox, modelconfigapi.Connections, modelconfigapi.Configurations, credentialapi.CredentialView, modelrouting.Connection, modelrouting.Configuration) {
	t.Helper()
	db := newTestDB(t)
	credentialtest.SetKey(t)
	connections, configurations := modelconfig.NewConnections(db), modelconfig.NewConfigurations(db)
	key, err := credential.New(db, nil).Create(credentialapi.CredentialInput{Purpose: "model_api", Issuer: "deepseek", Name: "Saved model key", Value: "private-model-key"})
	if err != nil {
		t.Fatal(err)
	}
	connection, err := connections.Create(modelrouting.Connection{
		Name: "DeepSeek team", ProviderID: "deepseek", Protocol: modelrouting.ProtocolChat, BaseURL: "https://api.deepseek.com/v1/", CredentialID: key.ID,
		Models: []modelrouting.Model{{ID: "vendor/model-with/slashes", Input: []string{"text"}, ContextWindow: 128000, MaxTokens: 8192}},
	})
	if err != nil {
		t.Fatal(err)
	}
	configuration, err := configurations.Create(modelrouting.Configuration{Name: "  OpenCode team  ", Backend: "opencode",
		Binding: modelrouting.Binding{Kind: "connection", ConnectionID: connection.ID, ModelID: connection.Models[0].ID}})
	if err != nil {
		t.Fatal(err)
	}
	acp, port := fakeACPServer(t)
	t.Cleanup(acp.Close)
	ds := &dockerState{acpPort: port}
	s := newSandboxService(t, db, ds)
	s.modelBinding = func(backend string, binding *modelrouting.Binding) (modelrouting.Resolved, error) {
		return connections.Resolve(backend, *binding)
	}
	agent := agentapi.Agent{Name: "agentA", AcpBackend: "opencode", ModelBinding: &modelrouting.Binding{Kind: "configuration", ConfigurationID: configuration.ID}}
	var repos []models.SessionRepo
	if git {
		s.gitCredential = serviceGitValue
		s.project = serviceRepoLookup(projectapi.Project{ID: "p-gh", CredentialID: "gh"}, projectapi.Project{ID: "p-gl", CredentialID: "gl"})
		repos = []models.SessionRepo{
			{ProjectID: "p-gh", RepoURL: "https://github.com/team/web.git", RepoDirName: "web"},
			{ProjectID: "p-gl", RepoURL: "https://gitlab.com/team/api.git", RepoDirName: "api"},
		}
	}
	if err := s.skills.Save(agent); err != nil {
		t.Fatal(err)
	}
	agent, _ = s.skills.Get(agent.Name)
	row := &models.Sandbox{Name: "bound-live", Profile: agent.Name, Purpose: models.SandboxPurposeSolo, ThreadID: "bound-thread", Status: "creating", Token: "test-password", Repos: repos}
	if err := s.db.Create(row).Error; err != nil {
		t.Fatal(err)
	}
	s.startAgentContainer(row.ID, row.Name, agent.Name, row.ThreadID, "bound-run", row.Token, nil, agent, agentContainerExtra{Resident: true, Repos: repos})
	if err := s.db.First(row, row.ID).Error; err != nil || row.Status != "running" {
		t.Fatalf("start failed: %v status=%s error=%s", err, row.Status, row.Error)
	}
	t.Cleanup(func() { _ = s.Destroy(context.Background(), row.ID) })
	if len(row.ModelBindingFingerprint) != 64 || (git && row.GitBindingsFingerprint == "") {
		t.Fatal("applied binding fingerprints were not persisted")
	}
	encoded, _ := json.Marshal(row)
	if strings.Contains(string(encoded), row.ModelBindingFingerprint) || strings.Contains(string(encoded), "private-model-key") {
		t.Fatal("binding fingerprint or credential escaped through sandbox API")
	}
	return s, row, connections, configurations, key, connection, configuration
}

func TestLongLivedSandboxModelChangesBlockNextTurn(t *testing.T) {
	for _, change := range []string{"cleared key", "revoked key", "rotated key", "disabled configuration", "deleted configuration", "disabled connection", "changed model", "removed binding"} {
		t.Run(change, func(t *testing.T) {
			s, row, connections, configurations, key, connection, configuration := boundSandboxFixture(t, false)
			credentials := credential.New(s.db, nil)
			var err error
			switch change {
			case "cleared key":
				err = credentials.Clear(key.ID)
			case "revoked key":
				err = credentials.Revoke(key.ID)
			case "rotated key":
				_, err = credentials.Update(key.ID, credentialapi.CredentialInput{Value: "new-model-key"})
			case "disabled configuration":
				configuration.State = "disabled"
				_, err = configurations.Update(configuration.ID, configuration)
			case "deleted configuration":
				err = configurations.Delete(configuration.ID)
			case "disabled connection":
				connection.State = "disabled"
				_, err = connections.Update(connection.ID, connection)
			case "changed model":
				connection.Models = append(connection.Models, modelrouting.Model{ID: "another-model", Source: "manual"})
				_, err = connections.Update(connection.ID, connection)
				if err == nil {
					configuration.Binding.ModelID = "another-model"
					_, err = configurations.Update(configuration.ID, configuration)
				}
			case "removed binding":
				err = s.skills.Save(agentapi.Agent{Name: "agentA", AcpBackend: "opencode"})
			}
			if err != nil {
				t.Fatal(err)
			}
			if _, _, err := s.ChatWithTimeout(context.Background(), row.ID, "must not reach the old model", nil, 0, nil, nil); err == nil {
				t.Fatal("a new turn used stale model authorization")
			}
		})
	}
}

func TestLiveBindingFingerprintsSurviveReconnectAndRestart(t *testing.T) {
	s, row, _, _, _, _, _ := boundSandboxFixture(t, true)
	ctx := context.Background()
	for _, restart := range []bool{false, true} {
		if restart {
			s.teardownLive(row.ID)
		} else {
			s.live[row.ID].acp.Close()
		}
		if _, _, err := s.ChatWithTimeout(ctx, row.ID, "continue", nil, 0, nil, nil); err != nil {
			t.Fatalf("unchanged authorization failed after reconnect (restart=%v): %v", restart, err)
		}
		live := s.live[row.ID]
		if live.modelBindingFingerprint != row.ModelBindingFingerprint || live.gitBindingsFingerprint != row.GitBindingsFingerprint {
			t.Fatal("reconnect discarded applied authorization fingerprints")
		}
	}
	s.gitCredential = func(string) (runtime.GitCredentialValue, bool) { return runtime.GitCredentialValue{}, false }
	if _, _, err := s.ChatWithTimeout(ctx, row.ID, "revoked Git must block", nil, 0, nil, nil); err == nil {
		t.Fatal("chat ignored a revoked repository credential")
	}
}

func TestSandboxCreationRequiresSelectedModelConfiguration(t *testing.T) {
	db := newTestDB(t)
	ds := &dockerState{}
	s := newSandboxService(t, db, ds)
	if err := s.skills.Save(agentapi.Agent{Name: "agentA", AcpBackend: "cursor"}); err != nil {
		t.Fatal(err)
	}
	_, err := s.OpenSoloSandbox(context.Background(), SoloSandboxOpts{Profile: "agentA", SessionID: "missing-model"})
	if !hasCode(err, apperr.AgentModelConfigurationInvalid) {
		t.Fatalf("an unconfigured Agent started: %v", err)
	}
	var count int64
	db.Model(&models.Sandbox{}).Count(&count)
	if count != 0 || len(ds.fg.LastCreateEnv()) != 0 {
		t.Fatal("missing model configuration reached sandbox creation")
	}
}
