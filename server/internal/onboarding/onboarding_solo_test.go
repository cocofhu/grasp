package onboarding_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/agentcatalog"
	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"

	credentialapi "github.com/cocofhu/grasp/internal/credential/api"
	"github.com/cocofhu/grasp/internal/modelrouting"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/onboarding"
	onboardingapi "github.com/cocofhu/grasp/internal/onboarding/api"
)

func TestOnboardingCreatesEmptySoloOutsideWorkflow(t *testing.T) {
	for _, language := range []string{"zh-CN", "en"} {
		t.Run(language, func(t *testing.T) {
			svc := newOnboardingHarness(t)
			key, err := svc.Credentials.Create(credentialapi.CredentialInput{Purpose: "git", Type: "git", Provider: "github", Name: "Solo GitHub", EnvKey: "GITHUB_TOKEN", Value: "test-git-secret"})
			if err != nil {
				t.Fatal(err)
			}
			result, err := svc.Bootstrap(onboardingapi.OnboardingBootstrapRequest{
				ModelConfigurationID: "model-onboarding", Language: language, RepoCredentialID: key.ID,
				RepoURL: "https://github.com/example/app.git",
				Agents: []onboardingapi.OnboardingAgentChoice{
					{TemplateID: "clarify", ModelConfigurationID: "model-onboarding-alt"},
					{TemplateID: "implement"}, {TemplateID: "test_review"}, {TemplateID: "deliver"},
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			if result.SoloAgentID != onboarding.OnboardingSoloAgentName || len(result.AgentIDs) != 4 {
				t.Fatalf("Solo must be separate from workflow team: %+v", result)
			}
			solo, ok := svc.Skills.Get(result.SoloAgentID)
			if !ok {
				t.Fatal("Solo Agent is missing")
			}
			if len(solo.Files) != 1 || solo.Files[0].Path != "AGENTS.md" || !strings.Contains(solo.Files[0].Content, "AskQuestion") {
				t.Fatalf("Solo must only carry the AskQuestion instruction: %+v", solo.Files)
			}
			if zh := strings.Contains(solo.Files[0].Content, "不要调用"); zh != (language == "zh-CN") {
				t.Fatalf("Solo instruction is not in %s: %q", language, solo.Files[0].Content)
			}
			if !strings.Contains(solo.Files[0].Content, "ask_question") {
				t.Fatalf("Solo instruction must point to ask_question: %q", solo.Files[0].Content)
			}
			wantTools := []string{models.ToolAskQuestion, models.ToolAskForm, models.ToolSetArtifactPreview, models.ToolSetPreview}
			if solo.Capabilities == nil || solo.Capabilities.Interaction != models.InteractionAuto || !reflect.DeepEqual(solo.Capabilities.Tools, wantTools) {
				t.Fatalf("Solo capabilities = %+v, want tools %v", solo.Capabilities, wantTools)
			}
			if !reflect.DeepEqual(solo.Capabilities.Reads, []string{"*"}) {
				t.Fatalf("Solo reads = %v, want all artifacts", solo.Capabilities.Reads)
			}
			if len(solo.Env) != 0 || len(solo.CredentialBindings) != 0 {
				t.Fatalf("Solo must have no skills or workflow settings: %+v", solo)
			}
			wantMCP := []agentapi.MCPServer{}
			for _, id := range []string{agentcatalog.MCPPresetGraspTool, agentcatalog.MCPPresetBrowser, agentcatalog.MCPPresetDesktop} {
				m, ok := agentcatalog.MCPPresetServer(id)
				if !ok {
					t.Fatalf("preset %q is missing", id)
				}
				wantMCP = append(wantMCP, m)
			}
			if !reflect.DeepEqual(solo.MCP, wantMCP) {
				t.Fatalf("Solo MCP = %+v, want computer-use presets %+v", solo.MCP, wantMCP)
			}
			for _, m := range solo.MCP {
				if m.Name == "blender" {
					t.Fatalf("Solo must not default to the desktop-image-only Blender MCP: %+v", solo.MCP)
				}
			}
			if solo.AcpBackend != "cursor" || solo.InheritModel || solo.ModelBinding == nil || solo.ModelBinding.Kind != "configuration" || solo.ModelBinding.ConfigurationID != "model-onboarding" {
				t.Fatalf("Solo must use the selected default model: %+v", solo)
			}
			if solo.Layout.ConfigRoot != agentcatalog.DefaultConfigRootForBackend("cursor") || solo.Layout.WorkspaceDir != agentcatalog.DefaultWorkspaceDir {
				t.Fatalf("Solo layout is not runnable: %+v", solo.Layout)
			}
			workflow, ok := svc.WF.Get(result.WorkflowID)
			if !ok {
				t.Fatal("default workflow is missing")
			}
			for _, node := range workflow.Graph.Nodes {
				if models.AgentProfile(node.Config) == onboarding.OnboardingSoloAgentName {
					t.Fatal("Solo must not become a workflow node")
				}
			}
		})
	}
}

func TestOnboardingKeepsExistingSolo(t *testing.T) {
	svc := newOnboardingHarness(t)
	if err := svc.Skills.Save(agentapi.Agent{
		Name: onboarding.OnboardingSoloAgentName, AcpBackend: "cursor",
		ModelBinding: &modelrouting.Binding{Kind: "configuration", ConfigurationID: "model-onboarding-alt"},
		Files:        []agentapi.AgentFile{{Path: "AGENTS.md", Content: "My customized Solo instructions"}},
		Env:          map[string]string{"PROJECT_LANGUAGE": "Go"},
	}); err != nil {
		t.Fatal(err)
	}
	before, _ := svc.Skills.Get(onboarding.OnboardingSoloAgentName)
	for range 2 {
		result, err := svc.Bootstrap(onboardingapi.OnboardingBootstrapRequest{ModelConfigurationID: "model-onboarding"})
		if err != nil {
			t.Fatal(err)
		}
		if result.SoloAgentID != onboarding.OnboardingSoloAgentName {
			t.Fatalf("existing Solo identity = %q", result.SoloAgentID)
		}
		if !result.SoloLanguageKept {
			t.Fatal("expected a warning for custom instructions without a saved language")
		}
	}
	after, ok := svc.Skills.Get(onboarding.OnboardingSoloAgentName)
	if !ok || !reflect.DeepEqual(after, before) {
		t.Fatalf("existing Solo changed: before=%+v after=%+v", before, after)
	}
	if len(svc.Skills.List()) != 5 {
		t.Fatalf("bootstrap should create one Solo and four workflow Agents: %d", len(svc.Skills.List()))
	}
}

func TestOnboardingSwitchesSoloLanguage(t *testing.T) {
	for _, first := range []string{"zh-CN", "en"} {
		t.Run(first, func(t *testing.T) {
			svc := newOnboardingHarness(t)
			bootstrap := func(language string) agentapi.Agent {
				t.Helper()
				result, err := svc.Bootstrap(onboardingapi.OnboardingBootstrapRequest{Language: language, ModelConfigurationID: "model-onboarding"})
				if err != nil || result.SoloLanguageKept {
					t.Fatalf("bootstrap(%s) = %+v, %v", language, result, err)
				}
				solo, _ := svc.Skills.Get(result.SoloAgentID)
				return solo
			}
			solo := bootstrap(first)
			original := solo.Files[0]
			solo.Files = append(solo.Files, agentapi.AgentFile{Path: "skills/custom.md", Content: "user notes"})
			solo.Env["CUSTOM"] = "yes"
			solo.ModelBinding.ConfigurationID = "model-onboarding-alt"
			if err := svc.Skills.Save(solo); err != nil {
				t.Fatal(err)
			}
			before, _ := svc.Skills.Get(solo.Name)
			next := "en"
			if first == next {
				next = "zh-CN"
			}
			after := bootstrap(next)
			if after.Language != next || after.Files[0].Content == original.Content ||
				strings.Contains(after.Files[0].Content, "不要调用") != (next == "zh-CN") {
				t.Fatalf("Solo after switching to %s: %+v", next, after)
			}
			if again := bootstrap(next); !reflect.DeepEqual(again, after) {
				t.Fatalf("same-language rerun changed Solo: %+v", again)
			}
			if restored := bootstrap(first); !reflect.DeepEqual(restored, before) {
				t.Fatalf("round trip changed Solo: before=%+v after=%+v", before, restored)
			}
			// Old wizards installed either template before Agent had a language field.
			after.Language = ""
			if err := svc.Skills.Save(after); err != nil {
				t.Fatal(err)
			}
			if restored := bootstrap(first); !reflect.DeepEqual(restored, before) {
				t.Fatalf("legacy Solo changed unrelated settings: %+v", restored)
			}
		})
	}
}

func TestOnboardingReportsCustomizedSoloLanguage(t *testing.T) {
	editInstructions := func(a *agentapi.Agent) { a.Files[0].Content += "\nUser instructions" }
	removeInstructions := func(a *agentapi.Agent) { a.Files = nil }
	setEnglish := func(a *agentapi.Agent) { a.Language = "en" }
	for _, tc := range []struct {
		name, initial, target string
		edit                  func(*agentapi.Agent)
		wantWarning           bool
	}{
		{"edited Chinese instructions", "zh-CN", "zh-CN", editInstructions, false},
		{"edited English instructions", "en", "en", editInstructions, false},
		{"removed instructions", "en", "en", removeInstructions, false},
		{"switch with edited instructions", "zh-CN", "en", editInstructions, true},
		{"switch with removed instructions", "zh-CN", "en", removeInstructions, true},
		{"edited language", "zh-CN", "zh-CN", setEnglish, true},
		{"instructions and language disagree", "zh-CN", "en", setEnglish, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc := newOnboardingHarness(t)
			req := onboardingapi.OnboardingBootstrapRequest{ModelConfigurationID: "model-onboarding", Language: tc.initial}
			result, err := svc.Bootstrap(req)
			if err != nil {
				t.Fatal(err)
			}
			solo, _ := svc.Skills.Get(result.SoloAgentID)
			tc.edit(&solo)
			if err := svc.Skills.Save(solo); err != nil {
				t.Fatal(err)
			}
			before, _ := svc.Skills.Get(solo.Name)
			req.Language = tc.target
			result, err = svc.Bootstrap(req)
			if err != nil || result.SoloLanguageKept != tc.wantWarning {
				t.Fatalf("bootstrap(%s): warning = %v, want %v, err = %v", tc.target, result.SoloLanguageKept, tc.wantWarning, err)
			}
			if after, _ := svc.Skills.Get(solo.Name); !reflect.DeepEqual(after, before) {
				t.Fatalf("customized Solo changed: before=%+v after=%+v", before, after)
			}
		})
	}
}

func TestOnboardingKeepsUnusableSoloFiles(t *testing.T) {
	for _, file := range []string{agentcatalog.WorkDirName, "agent.json"} {
		t.Run(file, func(t *testing.T) {
			svc := newOnboardingHarness(t)
			req := onboardingapi.OnboardingBootstrapRequest{ModelConfigurationID: "model-onboarding", Language: "zh-CN"}
			result, err := svc.Bootstrap(req)
			if err != nil {
				t.Fatal(err)
			}
			workspace := svc.Skills.WorkDir(result.SoloAgentID)
			if workspace == "" {
				t.Fatal("bootstrap did not create a Solo workspace")
			}
			path := filepath.Join(filepath.Dir(workspace), file)
			if err := os.Rename(path, path+".original"); err != nil {
				t.Fatal(err)
			}
			const content = "user data"
			if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
			for _, target := range []string{"zh-CN", "en"} {
				req.Language = target
				result, err := svc.Bootstrap(req)
				wantWarning := file == "agent.json" || target != "zh-CN"
				if err != nil || result.SoloLanguageKept != wantWarning {
					t.Fatalf("bootstrap(%s): warning = %v, want %v, err = %v", target, result.SoloLanguageKept, wantWarning, err)
				}
				if data, err := os.ReadFile(path); err != nil || string(data) != content {
					t.Fatalf("preserved %s = %q, %v", file, data, err)
				}
			}
		})
	}
}

func TestOnboardingUpdatesOnlySoloLanguageFiles(t *testing.T) {
	svc := newOnboardingHarness(t)
	req := onboardingapi.OnboardingBootstrapRequest{ModelConfigurationID: "model-onboarding", Language: "en"}
	result, err := svc.Bootstrap(req)
	if err != nil {
		t.Fatal(err)
	}
	work := svc.Skills.WorkDir(result.SoloAgentID)
	script := filepath.Join(work, "my-tool")
	if err := os.WriteFile(script, []byte("custom"), 0o755); err != nil {
		t.Fatal(err)
	}
	stat, err := os.Stat(script)
	if err != nil {
		t.Fatal(err)
	}

	config := filepath.Join(filepath.Dir(work), "agent.json")
	data, err := os.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}
	fields["userExtension"] = json.RawMessage(`{"value":42}`)
	data, err = json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config, data, 0o644); err != nil {
		t.Fatal(err)
	}
	req.Language = "zh-CN"
	if result, err := svc.Bootstrap(req); err != nil || result.SoloLanguageKept {
		t.Fatalf("bootstrap = %+v, %v", result, err)
	}
	if current, err := os.Stat(script); err != nil || !os.SameFile(stat, current) || current.Mode() != stat.Mode() {
		t.Fatalf("custom executable replaced: %v, %v", current, err)
	}
	data, err = os.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Language      string
		UserExtension struct{ Value int }
	}
	if err := json.Unmarshal(data, &got); err != nil || got.Language != "zh-CN" || got.UserExtension.Value != 42 {
		t.Fatalf("updated config = %s, %v", data, err)
	}
}
