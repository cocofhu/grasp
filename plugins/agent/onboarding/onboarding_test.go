package onboarding_test

import (
	"crypto/rand"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode"

	"github.com/cocofhu/grasp/internal/crypto"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/agent/catalog/agentcatalogtest"
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	credential "github.com/cocofhu/grasp/plugins/agent/credentials"
	credentialapi "github.com/cocofhu/grasp/plugins/agent/credentials/api"
	"github.com/cocofhu/grasp/plugins/agent/lifecycle"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig"
	modelcatalog "github.com/cocofhu/grasp/plugins/agent/modelconfig/api/catalog"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/api/modelrouting"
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
	if n := len(svc.Skills.List()); n != 0 {
		t.Fatalf("no agents should be created without a model configuration, got %d", n)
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
	existing := agentapi.Agent{Name: "Implement", AcpBackend: "cursor", ModelBinding: modelrouting.ConfigurationReference("model-onboarding-alt")}
	if err := svc.Skills.Save(existing); err != nil {
		t.Fatal(err)
	}
	for _, language := range []string{"en", "zh-CN", "en"} {
		if _, err := svc.Bootstrap(onboardingapi.OnboardingBootstrapRequest{Language: language, ModelConfigurationID: "model-onboarding"}); err != nil {
			t.Fatal(err)
		}
		agent, ok := svc.Skills.Get(existing.Name)
		if !ok || len(svc.Skills.List()) != 2 || agent.ModelBinding == nil || agent.ModelBinding.ConfigurationID != existing.ModelBinding.ConfigurationID {
			t.Fatalf("setup modified the role roster: %+v", svc.Skills.List())
		}
	}
}

type onboardingFixture struct {
	*onboarding.Service
	Credentials *credential.Service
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
	skills := agentcatalogtest.New(root)
	removal := lifecycle.NewCredentialRemoval(db, credential.NewRemoval(db), modelconfig.DeleteConnectionsForCredential)
	creds := credential.New(db, removal.RemoveCredential)
	keyRow, err := creds.Create(credentialapi.CredentialInput{Purpose: "tool_auth", ToolID: "cursor", Name: "Onboarding key", Value: "test-key"})
	if err != nil {
		t.Fatal(err)
	}
	row := modelconfigtest.Configuration(modelrouting.Configuration{ID: "model-onboarding", Name: "Cursor model", Backend: "cursor", State: "active", Revision: 1, Binding: modelrouting.Binding{Kind: "platform", CredentialID: keyRow.ID, ModelID: "composer-2.5"}})
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	row.ID = "model-onboarding-alt"
	row.Name = "Cursor alternative"
	row.Binding.ModelID = "another-model"
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	skills.SetModelBindingResolver(func(backend string, binding *modelrouting.AgentBinding) error {
		_, err := modelcatalog.NewConnections(db).ResolveConfiguration(backend, *binding)
		return err
	})
	models := onboarding.NewModelSelection(modelcatalog.NewConfigurations(db), modelcatalog.NewConnections(db).ResolveConfiguration)
	svc := onboarding.New(skills, agentcatalogtest.NewShared(t.TempDir()), models)
	return &onboardingFixture{Service: svc, Credentials: creds}
}

func TestOnboardingRejectsInvalidAlternateBeforeSaving(t *testing.T) {
	svc := newOnboardingHarness(t)
	_, err := svc.Bootstrap(onboardingapi.OnboardingBootstrapRequest{ModelConfigurationID: "model-onboarding", ModelConfigurationIDs: []string{"model-onboarding", "missing"}})
	if err == nil || len(svc.Skills.List()) != 0 || len(svc.SharedAgent.Get().MCP) != 0 {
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
			if len(svc.Skills.List()) != 0 {
				t.Fatal("unavailable reference created partial resources")
			}
		})
	}
}

func TestOnboardingBootstrapCreatesAssistantInWizardLanguage(t *testing.T) {
	svc := newOnboardingHarness(t)
	if _, err := svc.Bootstrap(onboardingapi.OnboardingBootstrapRequest{ModelConfigurationID: "model-onboarding", Language: "en"}); err != nil {
		t.Fatal(err)
	}
	name := onboarding.DefaultAgentName
	agent, ok := svc.Skills.Get(name)
	if !ok {
		t.Fatalf("missing Agent %s", name)
	}
	if agent.Language != "en" {
		t.Errorf("%s language = %q, want en", name, agent.Language)
	}
	md, err := os.ReadFile(filepath.Join(svc.Skills.WorkDir(name), "AGENTS.md"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.ContainsFunc(string(md), func(r rune) bool { return unicode.Is(unicode.Han, r) }) {
		t.Errorf("%s AGENTS.md is not English:\n%s", name, md)
	}
}
