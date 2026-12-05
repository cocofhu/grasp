package services_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/modelrouting"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/services"
)

func TestOnboardingCreatesEmptySoloOutsideWorkflow(t *testing.T) {
	for _, language := range []string{"zh-CN", "en"} {
		t.Run(language, func(t *testing.T) {
			svc := newOnboardingHarness(t)
			key, err := svc.Credentials.Create(services.CredentialInput{Purpose: "git", Type: "git", Provider: "github", Name: "Solo GitHub", EnvKey: "GITHUB_TOKEN", Value: "test-git-secret"})
			if err != nil {
				t.Fatal(err)
			}
			result, err := svc.Bootstrap(services.OnboardingBootstrapRequest{
				ModelConfigurationID: "model-onboarding", Language: language, RepoCredentialID: key.ID,
				RepoURL: "https://github.com/example/app.git",
				Agents: []services.OnboardingAgentChoice{
					{TemplateID: "clarify", ModelConfigurationID: "model-onboarding-alt"},
					{TemplateID: "implement"}, {TemplateID: "test_review"}, {TemplateID: "deliver"},
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			if result.SoloAgentID != services.OnboardingSoloAgentName || len(result.AgentIDs) != 4 {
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
			wantMCP := []services.MCPServer{}
			for _, id := range []string{services.MCPPresetGraspTool, services.MCPPresetBrowser, services.MCPPresetDesktop} {
				m, ok := services.MCPPresetServer(id)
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
			if solo.Layout.ConfigRoot != services.DefaultConfigRootForBackend("cursor") || solo.Layout.WorkspaceDir != services.DefaultWorkspaceDir {
				t.Fatalf("Solo layout is not runnable: %+v", solo.Layout)
			}
			workflow, ok := svc.WF.Get(result.WorkflowID)
			if !ok {
				t.Fatal("default workflow is missing")
			}
			for _, node := range workflow.Graph.Nodes {
				if models.AgentProfile(node.Config) == services.OnboardingSoloAgentName {
					t.Fatal("Solo must not become a workflow node")
				}
			}
		})
	}
}

func TestOnboardingKeepsExistingSolo(t *testing.T) {
	svc := newOnboardingHarness(t)
	if err := svc.Skills.Save(services.Agent{
		Name: services.OnboardingSoloAgentName, AcpBackend: "cursor",
		ModelBinding: &modelrouting.Binding{Kind: "configuration", ConfigurationID: "model-onboarding-alt"},
		Files:        []services.AgentFile{{Path: "AGENTS.md", Content: "My customized Solo instructions"}},
		Env:          map[string]string{"PROJECT_LANGUAGE": "Go"},
	}); err != nil {
		t.Fatal(err)
	}
	before, _ := svc.Skills.Get(services.OnboardingSoloAgentName)
	for range 2 {
		result, err := svc.Bootstrap(services.OnboardingBootstrapRequest{ModelConfigurationID: "model-onboarding"})
		if err != nil {
			t.Fatal(err)
		}
		if result.SoloAgentID != services.OnboardingSoloAgentName {
			t.Fatalf("existing Solo identity = %q", result.SoloAgentID)
		}
	}
	after, ok := svc.Skills.Get(services.OnboardingSoloAgentName)
	if !ok || !reflect.DeepEqual(after, before) {
		t.Fatalf("existing Solo changed: before=%+v after=%+v", before, after)
	}
	if len(svc.Skills.List()) != 5 {
		t.Fatalf("bootstrap should create one Solo and four workflow Agents: %d", len(svc.Skills.List()))
	}
}
