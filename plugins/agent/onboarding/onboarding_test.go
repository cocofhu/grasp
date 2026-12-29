package onboarding_test

import (
	"crypto/rand"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/agent/catalog/agentcatalogtest"
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	credential "github.com/cocofhu/grasp/plugins/agent/credentials"
	credentialapi "github.com/cocofhu/grasp/plugins/agent/credentials/api"
	"github.com/cocofhu/grasp/plugins/agent/credentials/api/crypto"
	"github.com/cocofhu/grasp/plugins/agent/credentials/credentialtest"
	"github.com/cocofhu/grasp/plugins/agent/lifecycle"
	"github.com/cocofhu/grasp/plugins/agent/lifecycle/lifecycletest"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig"
	modelcatalog "github.com/cocofhu/grasp/plugins/agent/modelconfig/api/catalog"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/api/modelrouting"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/api/toolpolicy"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/modelconfigtest"
	"github.com/cocofhu/grasp/plugins/agent/onboarding"
	onboardingapi "github.com/cocofhu/grasp/plugins/agent/onboarding/api"
)

func TestOnboardingBootstrapRequiresModelConfiguration(t *testing.T) {
	svc := newOnboardingHarness(t)
	_, err := svc.Bootstrap(onboardingapi.OnboardingBootstrapRequest{
		ModelConfigurationID: "",
	})
	if err != onboardingapi.ErrOnboardingModelRequired {
		t.Fatalf("want ErrOnboardingModelRequired, got %v", err)
	}
	if roster, listErr := svc.Skills.List(); listErr != nil || len(roster) != 0 {
		t.Fatalf("no agents should be created without a model configuration, got %v (%v)", roster, listErr)
	}
}

func TestOnboardingBootstrapSeedsSharedBrowserMCPOnce(t *testing.T) {
	svc := newOnboardingHarness(t)
	cfg := svc.SharedAgent.Get()
	cfg.MCP = []agentapi.MCPServer{{Name: "chrome-devtools", Command: "custom-browser"}}
	if err := svc.SharedAgent.Save(cfg); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, err := svc.Bootstrap(onboardingapi.OnboardingBootstrapRequest{ModelConfigurationID: "model-onboarding"}); err != nil {
			t.Fatalf("bootstrap: %v", err)
		}
	}
	shared := svc.SharedAgent.Get()
	if len(shared.MCP) != 1 || shared.MCP[0].Command != "custom-browser" {
		t.Fatalf("an existing chrome-devtools entry must be kept as is: %+v", shared.MCP)
	}
}

func TestOnboardingRetryPreservesExistingRoleAndDoesNotRecreateOthers(t *testing.T) {
	svc := newOnboardingHarness(t)
	existing := agentapi.Agent{Name: "Implement", AcpBackend: onboardingBackend(), ModelBinding: modelrouting.ConfigurationReference("model-onboarding-alt")}
	if err := svc.Skills.Save(existing); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if _, err := svc.Bootstrap(onboardingapi.OnboardingBootstrapRequest{ModelConfigurationID: "model-onboarding"}); err != nil {
			t.Fatal(err)
		}
		agent, ok := svc.Skills.Get(existing.Name)
		if roster, listErr := svc.Skills.List(); listErr != nil || !ok || len(roster) != 2 || agent.ModelBinding == nil || agent.ModelBinding.ConfigurationID != existing.ModelBinding.ConfigurationID {
			t.Fatalf("setup modified the role roster: %+v (%v)", roster, listErr)
		}
	}
}

type onboardingFixture struct {
	*onboarding.Service
	Credentials *credential.Service
}

func onboardingBackend() clicatalog.Backend {
	return toolpolicy.Capabilities()[0].ToolID
}

func newOnboardingHarness(t *testing.T) *onboardingFixture {
	t.Helper()
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	t.Setenv(crypto.SecretsKeyEnv, base64.StdEncoding.EncodeToString(key))
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "onboarding.db"))
	if err != nil {
		t.Fatalf("db: %v", err)
	}
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	root := t.TempDir()
	removal := lifecycle.NewCredentialRemoval(db, credential.NewRemoval(db), modelconfig.DeleteConnectionsForCredential)
	creds := credential.New(db, removal.RemoveCredential)
	backend := onboardingBackend()
	value, model, alt := "test-key", "test-model", "another-model"
	switch backend {
	case clicatalog.BackendCodex:
		value = credentialtest.CodexLogin(t, "test-access", "test-refresh")
	case clicatalog.BackendOpenCode:
		model, alt = "opencode/test-model", "opencode/other-model"
	}
	keyRow, err := creds.Create(credentialapi.CredentialInput{Purpose: "tool_auth", ToolID: string(backend), Name: "Onboarding key", Value: value})
	if err != nil {
		t.Fatal(err)
	}
	binding := modelrouting.Binding{Kind: "platform", CredentialID: keyRow.ID, ModelID: model}
	if sites := toolpolicy.PlatformSites(string(backend)); len(sites) > 0 {
		binding.ToolSettings.Site = sites[0]
	}
	row := modelconfigtest.Configuration(modelrouting.Configuration{ID: "model-onboarding", Name: "Onboarding model", Backend: backend, State: "active", Revision: 1, Binding: binding})
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	row.ID = "model-onboarding-alt"
	row.Name = "Onboarding alternative"
	row.Binding.ModelID = alt
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	skills := agentcatalogtest.NewWithOptions(root, agentcatalogtest.Options{ValidateModelBinding: func(backend string, binding *modelrouting.AgentBinding) error {
		_, err := lifecycletest.NewConnections(db).ResolveConfiguration(backend, *binding)
		return err
	}})
	models := onboarding.NewModelSelection(modelcatalog.NewConfigurations(db), lifecycletest.NewConnections(db).ResolveConfiguration)
	svc := onboarding.New(skills, agentcatalogtest.NewShared(t.TempDir()), models)
	return &onboardingFixture{Service: svc, Credentials: creds}
}

func TestOnboardingRejectsInvalidAlternateBeforeSaving(t *testing.T) {
	svc := newOnboardingHarness(t)
	_, err := svc.Bootstrap(onboardingapi.OnboardingBootstrapRequest{ModelConfigurationID: "model-onboarding", ModelConfigurationIDs: []string{"model-onboarding", "missing"}})
	if roster, listErr := svc.Skills.List(); listErr != nil || err == nil || len(roster) != 0 || len(svc.SharedAgent.Get().MCP) != 0 {
		t.Fatalf("invalid alternate should leave setup untouched: %v", err)
	}
}

func TestOnboardingRejectsRevokedOrMissingReferences(t *testing.T) {
	for _, mode := range []string{"missing-model", "revoked-model-key"} {
		t.Run(mode, func(t *testing.T) {
			svc := newOnboardingHarness(t)
			request := onboardingapi.OnboardingBootstrapRequest{ModelConfigurationID: "model-onboarding"}
			switch mode {
			case "missing-model":
				request.ModelConfigurationID = "missing"
			case "revoked-model-key":
				credentials, err := svc.Credentials.List()
				if err != nil {
					t.Fatal(err)
				}
				for _, credential := range credentials {
					if credential.Configured {
						if err := svc.Credentials.Revoke(credential.ID); err != nil {
							t.Fatal(err)
						}
					}
				}
			}
			if _, err := svc.Bootstrap(request); err == nil {
				t.Fatal("unavailable reference accepted")
			}
			if roster, listErr := svc.Skills.List(); listErr != nil || len(roster) != 0 {
				t.Fatal("unavailable reference created partial resources")
			}
		})
	}
}

func TestOnboardingBootstrapCreatesAssistantWithEnglishInstructions(t *testing.T) {
	svc := newOnboardingHarness(t)
	if _, err := svc.Bootstrap(onboardingapi.OnboardingBootstrapRequest{ModelConfigurationID: "model-onboarding"}); err != nil {
		t.Fatal(err)
	}
	name := onboarding.DefaultAgentName
	_, ok := svc.Skills.Get(name)
	if !ok {
		t.Fatalf("missing Agent %s", name)
	}
	md, err := os.ReadFile(filepath.Join(svc.Skills.WorkDir(name), "AGENTS.md"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.ContainsFunc(string(md), func(r rune) bool { return unicode.Is(unicode.Han, r) }) {
		t.Errorf("%s AGENTS.md is not English:\n%s", name, md)
	}
}
