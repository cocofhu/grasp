package onboarding_test

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode"

	"github.com/cocofhu/grasp/internal/agentcatalog/agentcatalogtest"
	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"
	"github.com/cocofhu/grasp/internal/agentcatalog/api/profile"
	"github.com/cocofhu/grasp/internal/clicatalog"
	"github.com/cocofhu/grasp/internal/credential"
	credentialapi "github.com/cocofhu/grasp/internal/credential/api"
	"github.com/cocofhu/grasp/internal/crypto"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/lifecycle"
	"github.com/cocofhu/grasp/internal/modelconfig"
	modelcatalog "github.com/cocofhu/grasp/internal/modelconfig/api/catalog"
	"github.com/cocofhu/grasp/internal/modelconfig/api/modelrouting"
	"github.com/cocofhu/grasp/internal/modelconfig/modelconfigtest"
	"github.com/cocofhu/grasp/internal/onboarding"
	onboardingapi "github.com/cocofhu/grasp/internal/onboarding/api"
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

func TestOnboardingBootstrapRejectsCustomNames(t *testing.T) {
	svc := newOnboardingHarness(t)
	_, err := svc.Bootstrap(onboardingapi.OnboardingBootstrapRequest{
		ModelConfigurationID: "model-onboarding",
		Agents: []onboardingapi.OnboardingAgentChoice{
			{TemplateID: "clarify", Name: " 产品澄清 "},
			{TemplateID: "implement", Name: "编码", ModelConfigurationID: "model-onboarding-alt"},
			{TemplateID: "test_review", Name: "测试评审"},
			{TemplateID: "deliver", Name: "交付"},
		},
	})
	if !errors.Is(err, onboardingapi.ErrOnboardingInvalidTeam) {
		t.Fatalf("want ErrOnboardingInvalidTeam, got %v", err)
	}
	if n := len(svc.Skills.List()); n != 0 {
		t.Fatalf("custom names must not create agents, got %d", n)
	}
}

func TestOnboardingBootstrapSetsModelOnCanonicalName(t *testing.T) {
	svc := newOnboardingHarness(t)
	res, err := svc.Bootstrap(onboardingapi.OnboardingBootstrapRequest{
		ModelConfigurationID: "model-onboarding",
		Agents: []onboardingapi.OnboardingAgentChoice{
			{TemplateID: "clarify", Name: "需求澄清"},
			{TemplateID: "implement", Name: "实现", ModelConfigurationID: "model-onboarding-alt"},
			{TemplateID: "test_review"},
			{TemplateID: "deliver", Name: "交付"},
		},
	})
	if err != nil {
		t.Fatalf("bootstrap: %v", err)
	}
	if got := strings.Join(res.AgentIDs, ","); got != "需求澄清,实现,测试评审,交付" {
		t.Fatalf("agents = %s", got)
	}
	impl, ok := svc.Skills.Get("实现")
	if !ok || impl.ModelBinding == nil || impl.ModelBinding.ConfigurationID != "model-onboarding-alt" {
		t.Fatalf("implement model binding = %#v", impl.ModelBinding)
	}
	if clarify, _ := svc.Skills.Get("需求澄清"); clarify.ModelBinding == nil || clarify.ModelBinding.ConfigurationID != "model-onboarding" {
		t.Fatalf("clarify must reference selected configuration: %#v", clarify.ModelBinding)
	}
}

func TestOnboardingBootstrapRejectsMissingRole(t *testing.T) {
	svc := newOnboardingHarness(t)
	_, err := svc.Bootstrap(onboardingapi.OnboardingBootstrapRequest{
		ModelConfigurationID: "model-onboarding",
		Agents: []onboardingapi.OnboardingAgentChoice{
			{TemplateID: "clarify"},
			{TemplateID: "implement"},
		},
	})
	if !errors.Is(err, onboardingapi.ErrOnboardingInvalidTeam) {
		t.Fatalf("want ErrOnboardingInvalidTeam, got %v", err)
	}
	if n := len(svc.Skills.List()); n != 0 {
		t.Fatalf("missing role must not create agents, got %d", n)
	}
}

func TestOnboardingBootstrapKeepsExistingAndFillsMissing(t *testing.T) {
	svc := newOnboardingHarness(t)
	kept := agentapi.Agent{Name: "需求澄清", AcpBackend: clicatalog.BackendCursor, Env: map[string]string{"MARKER": "keep"}}
	if err := svc.Skills.Save(kept); err != nil {
		t.Fatalf("seed: %v", err)
	}
	res, err := svc.Bootstrap(onboardingapi.OnboardingBootstrapRequest{ModelConfigurationID: "model-onboarding"})
	if err != nil {
		t.Fatalf("bootstrap: %v", err)
	}
	if got := strings.Join(res.AgentIDs, ","); got != "需求澄清,实现,测试评审,交付" {
		t.Fatalf("agents = %s", got)
	}
	got, ok := svc.Skills.Get("需求澄清")
	if !ok || got.Env["MARKER"] != "keep" {
		t.Fatalf("existing agent overwritten: %+v", got.Env)
	}
	if _, ok := svc.Skills.Get("交付"); !ok {
		t.Fatal("missing canonical name was not created")
	}
	if n := len(svc.Skills.List()); n != 5 {
		t.Fatalf("agents = %d, want four roles and Conversation", n)
	}
}

func TestOnboardingBootstrapRejectsInvalidTeam(t *testing.T) {
	cases := map[string][]onboardingapi.OnboardingAgentChoice{
		"missing clarify": {{TemplateID: "implement"}, {TemplateID: "test_review"}},
		"unknown":         {{TemplateID: "clarify"}, {TemplateID: "implement"}, {TemplateID: "deploy"}},
		"duplicate id":    {{TemplateID: "clarify"}, {TemplateID: "implement"}, {TemplateID: "implement"}},
		"duplicate name":  {{TemplateID: "clarify", Name: "同名"}, {TemplateID: "implement", Name: "同名"}},
	}
	for name, team := range cases {
		t.Run(name, func(t *testing.T) {
			svc := newOnboardingHarness(t)
			_, err := svc.Bootstrap(onboardingapi.OnboardingBootstrapRequest{ModelConfigurationID: "model-onboarding", Agents: team})
			if !errors.Is(err, onboardingapi.ErrOnboardingInvalidTeam) {
				t.Fatalf("want ErrOnboardingInvalidTeam, got %v", err)
			}
			if n := len(svc.Skills.List()); n != 0 {
				t.Fatalf("no agents should be created, got %d", n)
			}
		})
	}
	svc := newOnboardingHarness(t)
	_, err := svc.Bootstrap(onboardingapi.OnboardingBootstrapRequest{
		ModelConfigurationID: "model-onboarding",
		Agents: []onboardingapi.OnboardingAgentChoice{
			{TemplateID: "clarify", Name: "a/b"},
			{TemplateID: "implement", Name: "实现"},
			{TemplateID: "test_review", Name: "测试评审"},
			{TemplateID: "deliver", Name: "交付"},
		},
	})
	if !errors.Is(err, profile.ErrInvalidAgentName) {
		t.Fatalf("want ErrInvalidAgentName, got %v", err)
	}
	if n := len(svc.Skills.List()); n != 0 {
		t.Fatalf("invalid name must not create agents, got %d", n)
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

func TestOnboardingRejectsInvalidModelOverrideBeforeSaving(t *testing.T) {
	svc := newOnboardingHarness(t)
	_, err := svc.Bootstrap(onboardingapi.OnboardingBootstrapRequest{ModelConfigurationID: "model-onboarding", Agents: []onboardingapi.OnboardingAgentChoice{{TemplateID: "clarify"}, {TemplateID: "implement", ModelConfigurationID: "missing"}, {TemplateID: "test_review"}, {TemplateID: "deliver"}}})
	if err == nil {
		t.Fatal("missing model override accepted")
	}
	if len(svc.Skills.List()) != 0 {
		t.Fatal("invalid model created partial resources")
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

// An English wizard creates English Agents: their language and their role
// packs, the Conversation Agent included.
func TestOnboardingBootstrapCreatesAgentsInWizardLanguage(t *testing.T) {
	svc := newOnboardingHarness(t)
	if _, err := svc.Bootstrap(onboardingapi.OnboardingBootstrapRequest{ModelConfigurationID: "model-onboarding", Language: "en"}); err != nil {
		t.Fatal(err)
	}
	for _, name := range append(append([]string(nil), svc.Skills.Builtins().CanonicalOnboardingNames(lang.EN)...), onboarding.DefaultAgentName) {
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
}
