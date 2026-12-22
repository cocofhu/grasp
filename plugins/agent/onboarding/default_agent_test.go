package onboarding_test

import (
	"encoding/json"
	"github.com/cocofhu/grasp/plugins/agent/api/grants"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/profile"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/api/modelrouting"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/plugins/agent/onboarding"
	onboardingapi "github.com/cocofhu/grasp/plugins/agent/onboarding/api"
)

func TestOnboardingCreatesDefaultAgentWithExplicitGrants(t *testing.T) {
	for _, language := range []string{"zh-CN", "en"} {
		t.Run(language, func(t *testing.T) {
			svc := newOnboardingHarness(t)
			result, err := svc.Bootstrap(onboardingapi.OnboardingBootstrapRequest{
				ModelConfigurationID: "model-onboarding", Language: language,
			})
			if err != nil {
				t.Fatal(err)
			}
			if result.DefaultAgentID != onboarding.DefaultAgentName || len(svc.Skills.List()) != 1 {
				t.Fatalf("expected only the default Assistant: %+v", result)
			}
			assistant, ok := svc.Skills.Get(result.DefaultAgentID)
			if !ok {
				t.Fatal("DefaultAgent Agent is missing")
			}
			requireDefaultAgentRules(t, assistant, language)
			requireDefaultAgentGrants(t, assistant)
			requireDefaultAgentModel(t, assistant)

		})
	}
}

func TestOnboardingKeepsExistingDefaultAgent(t *testing.T) {
	svc := newOnboardingHarness(t)
	if err := svc.Skills.Save(agentapi.Agent{
		Name: onboarding.DefaultAgentName, AcpBackend: "cursor",
		ModelBinding: &modelrouting.AgentBinding{Kind: "configuration", ConfigurationID: "model-onboarding-alt"},
		Files:        []agentapi.AgentFile{{Path: "AGENTS.md", Content: "My customized DefaultAgent instructions"}},
		Env:          map[string]string{"PROJECT_LANGUAGE": "Go"},
	}); err != nil {
		t.Fatal(err)
	}
	before, _ := svc.Skills.Get(onboarding.DefaultAgentName)
	for range 2 {
		result, err := svc.Bootstrap(onboardingapi.OnboardingBootstrapRequest{ModelConfigurationID: "model-onboarding"})
		if err != nil {
			t.Fatal(err)
		}
		if result.DefaultAgentID != onboarding.DefaultAgentName {
			t.Fatalf("existing DefaultAgent identity = %q", result.DefaultAgentID)
		}
		if !result.DefaultAgentLanguageKept {
			t.Fatal("expected a warning for custom instructions without a saved language")
		}
	}
	after, ok := svc.Skills.Get(onboarding.DefaultAgentName)
	if !ok || !reflect.DeepEqual(after, before) {
		t.Fatalf("existing DefaultAgent changed: before=%+v after=%+v", before, after)
	}
	if len(svc.Skills.List()) != 1 {
		t.Fatalf("bootstrap should keep only the existing Assistant: %d", len(svc.Skills.List()))
	}
}

func TestOnboardingSwitchesDefaultAgentLanguage(t *testing.T) {
	for _, tc := range []struct{ first, next string }{{"zh-CN", "en"}, {"en", "zh-CN"}} {
		t.Run(tc.first, func(t *testing.T) {
			checkDefaultAgentLanguageSwitch(t, tc.first, tc.next)
		})
	}
}

func checkDefaultAgentLanguageSwitch(t *testing.T, first, next string) {
	t.Helper()
	svc := newOnboardingHarness(t)
	bootstrap := func(language string) agentapi.Agent {
		t.Helper()
		result, err := svc.Bootstrap(onboardingapi.OnboardingBootstrapRequest{Language: language, ModelConfigurationID: "model-onboarding"})
		if err != nil || result.DefaultAgentLanguageKept {
			t.Fatalf("bootstrap(%s) = %+v, %v", language, result, err)
		}
		assistant, _ := svc.Skills.Get(result.DefaultAgentID)
		return assistant
	}
	assistant := bootstrap(first)
	original := assistant.Files[0]
	assistant.Files = append(assistant.Files, agentapi.AgentFile{Path: "skills/custom.md", Content: "user notes"})
	assistant.Env["CUSTOM"] = "yes"
	assistant.ModelBinding.ConfigurationID = "model-onboarding-alt"
	if err := svc.Skills.Save(assistant); err != nil {
		t.Fatal(err)
	}
	before, _ := svc.Skills.Get(assistant.Name)
	after := bootstrap(next)
	if after.Language != next || after.Files[0].Content == original.Content ||
		strings.Contains(after.Files[0].Content, "不要调用") != (next == "zh-CN") {
		t.Fatalf("DefaultAgent after switching to %s: %+v", next, after)
	}
	if again := bootstrap(next); !reflect.DeepEqual(again, after) {
		t.Fatalf("same-language rerun changed DefaultAgent: %+v", again)
	}
	if restored := bootstrap(first); !reflect.DeepEqual(restored, before) {
		t.Fatalf("round trip changed DefaultAgent: before=%+v after=%+v", before, restored)
	}
	after.Language = ""
	if err := svc.Skills.Save(after); err != nil {
		t.Fatal(err)
	}
	unspecified, _ := svc.Skills.Get(after.Name)
	result, err := svc.Bootstrap(onboardingapi.OnboardingBootstrapRequest{Language: first, ModelConfigurationID: "model-onboarding"})
	if err != nil || !result.DefaultAgentLanguageKept {
		t.Fatalf("missing language should require confirmation: %+v, %v", result, err)
	}
	if current, _ := svc.Skills.Get(after.Name); !reflect.DeepEqual(current, unspecified) {
		t.Fatal("onboarding overwrote an Agent without a saved language")
	}
}

func TestOnboardingReportsCustomizedDefaultAgentLanguage(t *testing.T) {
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
			assistant, _ := svc.Skills.Get(result.DefaultAgentID)
			tc.edit(&assistant)
			if err := svc.Skills.Save(assistant); err != nil {
				t.Fatal(err)
			}
			before, _ := svc.Skills.Get(assistant.Name)
			req.Language = tc.target
			result, err = svc.Bootstrap(req)
			if err != nil || result.DefaultAgentLanguageKept != tc.wantWarning {
				t.Fatalf("bootstrap(%s): warning = %v, want %v, err = %v", tc.target, result.DefaultAgentLanguageKept, tc.wantWarning, err)
			}
			if after, _ := svc.Skills.Get(assistant.Name); !reflect.DeepEqual(after, before) {
				t.Fatalf("customized DefaultAgent changed: before=%+v after=%+v", before, after)
			}
		})
	}
}

func TestOnboardingKeepsUnusableDefaultAgentFiles(t *testing.T) {
	for _, file := range []string{profile.WorkDirName, "agent.json"} {
		t.Run(file, func(t *testing.T) {
			svc := newOnboardingHarness(t)
			req := onboardingapi.OnboardingBootstrapRequest{ModelConfigurationID: "model-onboarding", Language: "zh-CN"}
			result, err := svc.Bootstrap(req)
			if err != nil {
				t.Fatal(err)
			}
			workspace := svc.Skills.WorkDir(result.DefaultAgentID)
			if workspace == "" {
				t.Fatal("bootstrap did not create a DefaultAgent workspace")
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
				if err != nil || result.DefaultAgentLanguageKept != wantWarning {
					t.Fatalf("bootstrap(%s): warning = %v, want %v, err = %v", target, result.DefaultAgentLanguageKept, wantWarning, err)
				}
				if data, err := os.ReadFile(path); err != nil || string(data) != content {
					t.Fatalf("preserved %s = %q, %v", file, data, err)
				}
			}
		})
	}
}

func TestOnboardingUpdatesOnlyDefaultAgentLanguageFiles(t *testing.T) {
	svc := newOnboardingHarness(t)
	req := onboardingapi.OnboardingBootstrapRequest{ModelConfigurationID: "model-onboarding", Language: "en"}
	result, err := svc.Bootstrap(req)
	if err != nil {
		t.Fatal(err)
	}
	work := svc.Skills.WorkDir(result.DefaultAgentID)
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
	if result, err := svc.Bootstrap(req); err != nil || result.DefaultAgentLanguageKept {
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

func requireDefaultAgentRules(t *testing.T, assistant agentapi.Agent, language string) {
	t.Helper()
	if len(assistant.Files) != 1 || assistant.Files[0].Path != "AGENTS.md" || !strings.Contains(assistant.Files[0].Content, "AskQuestion") {
		t.Fatalf("DefaultAgent must only carry the AskQuestion instruction: %+v", assistant.Files)
	}
	if zh := strings.Contains(assistant.Files[0].Content, "不要调用"); zh != (language == "zh-CN") {
		t.Fatalf("DefaultAgent instruction is not in %s: %q", language, assistant.Files[0].Content)
	}
	if !strings.Contains(assistant.Files[0].Content, "ask_question") {
		t.Fatalf("DefaultAgent instruction must point to ask_question: %q", assistant.Files[0].Content)
	}
}

func requireDefaultAgentGrants(t *testing.T, assistant agentapi.Agent) {
	t.Helper()
	wantTools := []string{models.ToolAskQuestion, models.ToolAskForm, models.ToolSetArtifactPreview, models.ToolSetPreview,
		"read_artifact", "write_artifact", "list_artifacts", "upload_image_artifact", "get_history", "read_reference", "send_file", "upload_file_artifact", "send_artifact"}
	wantTools = slices.DeleteFunc(wantTools, func(name string) bool { return !grants.IsGrantable(name) })
	slices.Sort(wantTools)
	if assistant.Capabilities == nil {
		t.Fatal("missing grants")
	}
	gotTools := slices.Clone(assistant.Capabilities.Tools)
	slices.Sort(gotTools)
	if !slices.Equal(gotTools, wantTools) {
		t.Fatalf("DefaultAgent capabilities = %+v, want tools %v", assistant.Capabilities, wantTools)
	}
	if len(assistant.Env) != 0 || len(assistant.CredentialBindings) != 0 {
		t.Fatalf("DefaultAgent inherited credentials or environment settings: %+v", assistant)
	}
	wantMCP := []agentapi.MCPServer{}
	for _, id := range []string{profile.MCPPresetGraspTool, profile.MCPPresetBrowser, profile.MCPPresetDesktop} {
		m, ok := profile.MCPPresetServer(id)
		if !ok {
			t.Fatalf("preset %q is missing", id)
		}
		wantMCP = append(wantMCP, m)
	}
	if !reflect.DeepEqual(assistant.MCP, wantMCP) {
		t.Fatalf("DefaultAgent MCP = %+v, want computer-use presets %+v", assistant.MCP, wantMCP)
	}
	for _, m := range assistant.MCP {
		if m.Name == "blender" {
			t.Fatalf("DefaultAgent must not default to the desktop-image-only Blender MCP: %+v", assistant.MCP)
		}
	}
}

func requireDefaultAgentModel(t *testing.T, assistant agentapi.Agent) {
	t.Helper()
	if assistant.AcpBackend != "cursor" || assistant.ModelBinding == nil || assistant.ModelBinding.Kind != "configuration" || assistant.ModelBinding.ConfigurationID != "model-onboarding" {
		t.Fatalf("DefaultAgent must use the selected default model: %+v", assistant)
	}
	if assistant.Layout.ConfigRoot != profile.DefaultConfigRootForBackend("cursor") || assistant.Layout.WorkspaceDir != profile.DefaultWorkspaceDir {
		t.Fatalf("DefaultAgent layout is not runnable: %+v", assistant.Layout)
	}
}
