package resident

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"
	"github.com/cocofhu/grasp/internal/clicatalog"
	"github.com/cocofhu/grasp/internal/codexlogin"
	"github.com/cocofhu/grasp/internal/codexlogin/codexlogintest"
	"github.com/cocofhu/grasp/internal/codexoauth"
	"github.com/cocofhu/grasp/internal/credential"
	credentialapi "github.com/cocofhu/grasp/internal/credential/api"
	"github.com/cocofhu/grasp/internal/credential/credentialtest"
	"github.com/cocofhu/grasp/internal/lifecycle"
	"github.com/cocofhu/grasp/internal/modelconfig"
	"github.com/cocofhu/grasp/internal/modelrouting"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/runtime"
)

func TestInstallLiveCodexWithoutHubWritesTokenFreeCopy(t *testing.T) {
	s := newSandboxService(t, newTestDB(t), &dockerState{})
	home := t.TempDir()
	access := credentialtest.CodexAccess(3, time.Date(2028, 1, 1, 0, 0, 0, 0, time.UTC))
	body := credentialtest.CodexLogin(t, access, "rt-fixture")
	env := map[string]string{runtime.EnvModelCredentialID: "fixture-login"}
	credential, version, err := s.codex.Install(clicatalog.BackendCodex, home, body, env)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, runtime.CodexAuthFileName)
	sandboxCopy, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	codexlogintest.AssertSandboxCopy(t, string(sandboxCopy), access)
	if credential != "fixture-login" || version != runtime.CodexCopyVersion(string(sandboxCopy)) || info.Mode().Perm() != 0o600 {
		t.Fatalf("installed login identity or mode changed: credential=%q version=%q mode=%v", credential, version, info.Mode().Perm())
	}
}

func TestCodexLiveSandboxSurvivesRenewalAndRelogin(t *testing.T) {
	for _, expiry := range []time.Duration{time.Hour, 240 * time.Hour} {
		t.Run(expiry.String(), func(t *testing.T) {
			credentialtest.SetKey(t)
			db := newTestDB(t)
			removal := lifecycle.NewCredentialRemoval(db, credential.NewRemoval(db), modelconfig.DeleteConnectionsForCredential)
			creds := credential.New(db, removal.RemoveCredential)
			view, err := creds.Create(credentialapi.CredentialInput{
				Purpose: "tool_auth", ToolID: "codex", Type: "ai", Provider: "codex", Name: "Codex",
				Value: credentialtest.CodexLogin(t, credentialtest.CodexAccess(0, time.Now().Add(expiry)), "rt-0"),
			})
			if err != nil {
				t.Fatal(err)
			}
			hub := runtime.NewCodexLoginHub(nil)
			endpoint := codexlogintest.NewTokenEndpoint(t)
			manager := codexlogin.New(creds, hub, codexlogin.Config{AuthBaseURL: endpoint.URL, CheckInterval: time.Hour})
			t.Cleanup(manager.Stop)
			configurations := modelconfig.NewConfigurations(db)
			configuration, err := configurations.Create(modelrouting.Configuration{
				Name: "Codex", Backend: "codex", Binding: modelrouting.Binding{Kind: "platform", CredentialID: view.ID},
			})
			if err != nil {
				t.Fatal(err)
			}
			acp, port := fakeACPServer(t)
			defer acp.Close()
			s := newSandboxService(t, db, &dockerState{acpPort: port})
			s.SetCodexLogins(hub)
			connections := modelconfig.NewConnections(db)
			s.modelBinding = func(backend string, binding *modelrouting.Binding) (modelrouting.Resolved, error) {
				return connections.Resolve(backend, *binding)
			}
			agent := agentapi.Agent{Name: "agentA", AcpBackend: "codex", ModelBinding: &modelrouting.Binding{Kind: "configuration", ConfigurationID: configuration.ID}}
			if err := s.skills.Save(agent); err != nil {
				t.Fatal(err)
			}
			agent, _ = s.skills.Get(agent.Name)
			row := models.Sandbox{Name: "codex-renewal", Profile: agent.Name, Purpose: models.SandboxPurposeSolo, ThreadID: "codex-thread", Status: "creating", Token: "test-password"}
			if err := s.db.Create(&row).Error; err != nil {
				t.Fatal(err)
			}
			s.startAgentContainer(row.ID, row.Name, row.Profile, row.ThreadID, "bound-run", row.Token, nil, agent, agentContainerExtra{Resident: true})
			if err := s.db.First(&row, row.ID).Error; err != nil || row.Status != "running" {
				t.Fatalf("sandbox did not start: %v %s", err, row.Error)
			}
			defer func() { _ = s.Destroy(context.Background(), row.ID) }()
			out, version, err := manager.EnsureFresh(context.Background(), view.ID)
			if err != nil {
				t.Fatal(err)
			}
			file := codexlogintest.NewSandboxFile(out)
			hub.Register(view.ID, fmt.Sprintf("sandbox:%d", row.ID), file, "/root/.codex/auth.json", version)
			chat := func() {
				t.Helper()
				if _, _, err := s.ChatWithTimeout(context.Background(), row.ID, "continue", nil, 0, nil, nil); err != nil {
					t.Fatalf("a platform-managed login could not continue: %v", err)
				}
			}
			chat() // Includes renewal during sandbox preparation when expiry=1h.
			if _, _, err := manager.ForceRefresh(context.Background(), view.ID, ""); err != nil {
				t.Fatal(err)
			}
			chat()
			user := credentialtest.CodexAccess(42, time.Now().Add(240*time.Hour))
			if _, err := creds.Update(view.ID, credentialapi.CredentialInput{Value: credentialtest.CodexLogin(t, user, "rt-user")}); err != nil {
				t.Fatal(err)
			}
			waitForSandboxLogin(t, file, user)
			chat()
			body, _ := file.Contents()
			codexlogintest.AssertSandboxCopy(t, body, user)
			// Route changes and revoked authorization still fail before chat.
			configuration.Binding.ModelID = "another-model"
			if _, err := configurations.Update(configuration.ID, configuration); err != nil {
				t.Fatal(err)
			}
			if _, _, err := s.ChatWithTimeout(context.Background(), row.ID, "changed model", nil, 0, nil, nil); err == nil {
				t.Fatal("changing the model bypassed the binding check")
			}
			if err := creds.Revoke(view.ID); err != nil {
				t.Fatal(err)
			}
			if _, _, err := s.ChatWithTimeout(context.Background(), row.ID, "revoked", nil, 0, nil, nil); err == nil {
				t.Fatal("a revoked credential remained usable")
			}
		})
	}
}

func waitForSandboxLogin(t *testing.T, file *codexlogintest.SandboxFile, wantAccess string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		body, _ := file.Contents()
		auth, err := codexoauth.ParseAuthFile(body)
		if err == nil && auth.AccessToken() == wantAccess {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the credential update did not reach the sandbox")
}
