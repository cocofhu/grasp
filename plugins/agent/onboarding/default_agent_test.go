package onboarding_test

import (
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/plugins/agent/api/grants"
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/profile"
	"github.com/cocofhu/grasp/plugins/agent/credentials/api/envauth"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/api/modelrouting"
	"github.com/cocofhu/grasp/plugins/agent/onboarding"
	onboardingapi "github.com/cocofhu/grasp/plugins/agent/onboarding/api"
)

func TestOnboardingCreatesDefaultAgentWithExplicitGrants(t *testing.T) {

	svc := newOnboardingHarness(t)
	result, err := svc.Bootstrap(onboardingapi.OnboardingBootstrapRequest{
		ModelConfigurationID: "model-onboarding",
	})
	if err != nil {
		t.Fatal(err)
	}
	if roster, listErr := svc.Skills.List(); listErr != nil || result.DefaultAgentID != onboarding.DefaultAgentName || len(roster) != 1 {
		t.Fatalf("expected only the default Assistant: %+v", result)
	}
	assistant, ok := svc.Skills.Get(result.DefaultAgentID)
	if !ok {
		t.Fatal("DefaultAgent Agent is missing")
	}
	requireDefaultAgentRules(t, assistant)
	requireDefaultAgentGrants(t, assistant)
	requireDefaultAgentModel(t, assistant)

}

func TestOnboardingKeepsExistingDefaultAgent(t *testing.T) {
	svc := newOnboardingHarness(t)
	if err := svc.Skills.Save(agentapi.Agent{
		Name: onboarding.DefaultAgentName, AcpBackend: onboardingBackend(),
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
	}
	after, ok := svc.Skills.Get(onboarding.DefaultAgentName)
	if !ok || !reflect.DeepEqual(after, before) {
		t.Fatalf("existing DefaultAgent changed: before=%+v after=%+v", before, after)
	}
	if roster, listErr := svc.Skills.List(); listErr != nil || len(roster) != 1 {
		t.Fatalf("bootstrap should keep only the existing Assistant: %v (%v)", roster, listErr)
	}
}

func requireDefaultAgentRules(t *testing.T, assistant agentapi.Agent) {
	t.Helper()
	if len(assistant.Files) != 1 || assistant.Files[0].Path != "AGENTS.md" || !strings.Contains(assistant.Files[0].Content, "AskQuestion") {
		t.Fatalf("DefaultAgent must only carry the AskQuestion instruction: %+v", assistant.Files)
	}
	if !strings.Contains(assistant.Files[0].Content, "When you need") {
		t.Fatal("missing English instructions")
	}
	if !strings.Contains(assistant.Files[0].Content, "ask_question") {
		t.Fatalf("DefaultAgent instruction must point to ask_question: %q", assistant.Files[0].Content)
	}
}

func requireDefaultAgentGrants(t *testing.T, assistant agentapi.Agent) {
	t.Helper()
	wantTools := []string{grants.ToolAskQuestion, grants.ToolAskForm, grants.ToolSetArtifactPreview, grants.ToolSetPreview,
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
	wantEnv := map[string]string{}
	switch onboardingBackend() {
	case clicatalog.BackendCodeBuddy:
		wantEnv[envauth.EnvCodeBuddyRegion] = "public"
	case clicatalog.BackendTrae:
		wantEnv[envauth.EnvTraeRegion] = "intl"
	case clicatalog.BackendKimiCode:
		wantEnv[envauth.EnvKimiCodeRegion] = "intl"
	default:
	}
	if !maps.Equal(assistant.Env, wantEnv) || len(assistant.CredentialBindings) != 0 {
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
	if assistant.AcpBackend != onboardingBackend() || assistant.ModelBinding == nil || assistant.ModelBinding.Kind != "configuration" || assistant.ModelBinding.ConfigurationID != "model-onboarding" {
		t.Fatalf("DefaultAgent must use the selected default model: %+v", assistant)
	}
	if assistant.Layout.ConfigRoot != profile.DefaultConfigRootForBackend(onboardingBackend()) || assistant.Layout.WorkspaceDir != profile.DefaultWorkspaceDir {
		t.Fatalf("DefaultAgent layout is not runnable: %+v", assistant.Layout)
	}
}
