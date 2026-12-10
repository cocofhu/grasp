package mcp

import (
	"context"

	"github.com/cocofhu/grasp/internal/mcp/structured"
	toolapi "github.com/cocofhu/grasp/internal/mcp/toolreg/api"
	"github.com/cocofhu/grasp/internal/mcp/toolreg/provider/artifact"
	"github.com/cocofhu/grasp/internal/mcp/toolreg/provider/file"
	"github.com/cocofhu/grasp/internal/mcp/toolreg/provider/history"
	"github.com/cocofhu/grasp/internal/mcp/toolreg/provider/interaction"
	"github.com/cocofhu/grasp/internal/mcp/toolreg/provider/live"
	"github.com/cocofhu/grasp/internal/mcp/toolreg/provider/outcome"
	"github.com/cocofhu/grasp/internal/mcp/toolreg/provider/page"
	"github.com/cocofhu/grasp/internal/mcp/toolreg/provider/plan"
	"github.com/cocofhu/grasp/internal/mcp/toolreg/provider/preview"
	structuredprovider "github.com/cocofhu/grasp/internal/mcp/toolreg/provider/structured"
)

func newToolRegistry(host *Host) *toolapi.Registry {
	registry := &toolapi.Registry{}
	registry.Register(toolapi.Artifacts, artifact.Tools(artifact.Actions{
		WriteArtifact:       bindTool(host.toolWriteArtifact),
		ReadArtifact:        bindTool(host.toolReadArtifact),
		ListArtifacts:       bindTool(host.toolListArtifacts),
		UploadImageArtifact: bindTool(host.toolUploadImageArtifact),
	}))
	registry.Register(toolapi.History, history.Tools(history.Actions{
		ListRunHistory:   bindTool(host.toolListRunHistory),
		GetHistoryDetail: bindTool(host.toolGetHistoryDetail),
		GetHistory:       bindTool(host.getConversationHistory),
		ReadReference:    bindTool(host.readReference),
	}))
	registry.Register(toolapi.Interaction, interaction.Tools(interaction.Actions{
		AskQuestion: bindTool(host.toolAskQuestion),
		AskForm:     bindTool(host.toolAskForm),
	}))
	registry.Register(toolapi.Plans, plan.Tools(plan.Actions{
		SetPlan:          bindTool(host.toolSetPlan),
		GetPlan:          bindTool(host.toolGetPlan),
		UpdatePlanStatus: bindTool(host.toolUpdatePlanStatus),
	}))
	registry.Register(toolapi.Structured, structuredprovider.Tools(structuredprovider.Actions{
		SetClarifiedRequirement: bindTool(host.toolSetClarifiedRequirement),
		GetClarifiedRequirement: host.bindStructuredGetter("get_clarified_requirement", structured.ClarifiedRequirementArtifactName),
		SetRootCause:            bindTool(host.toolSetRootCause),
		GetRootCause:            host.bindStructuredGetter("get_root_cause", structured.RootCauseArtifactName),
		SetResearch:             bindTool(host.toolSetResearch),
		GetResearch:             host.bindStructuredGetter("get_research", structured.ResearchArtifactName),
		SetTestResult:           bindTool(host.toolSetTestResult),
		GetTestResult:           host.bindStructuredGetter("get_test_result", structured.TestResultArtifactName),
		SetReview:               bindTool(host.toolSetReview),
		GetReview:               host.bindStructuredGetter("get_review", structured.ReviewArtifactName),
		SetImplementationResult: bindTool(host.toolSetImplementationResult),
		GetImplementationResult: host.bindStructuredGetter("get_implementation_result", structured.ImplementationResultArtifactName),
		SetMergeRequest:         bindTool(host.toolSetMergeRequest),
		GetMergeRequest:         host.bindStructuredGetter("get_merge_request", structured.MergeRequestArtifactName),
		SetPreflight:            bindTool(host.toolSetPreflight),
		GetPreflight:            host.bindStructuredGetter("get_preflight", structured.PreflightArtifactName),
	}))
	registry.Register(toolapi.Preview, preview.Tools(preview.Actions{
		SetPreview:         bindTool(host.toolSetPreview),
		SetArtifactPreview: bindTool(host.toolSetArtifactPreview),
	}))
	registry.Register(toolapi.Outcome, outcome.Tools(outcome.Actions{
		NodeComplete: bindTool(host.toolNodeComplete),
	}))
	registry.Register(toolapi.File, file.Tools(file.Actions{
		SendFile:           bindNamedTool(host.runFileTool, "send_file"),
		UploadFileArtifact: bindNamedTool(host.runFileTool, "upload_file_artifact"),
		SendArtifact:       bindNamedTool(host.runFileTool, "send_artifact"),
	}))
	registry.Register(toolapi.Page, page.Tools(page.Actions{
		PageState:  bindNamedTool(host.runPageTool, "page_state"),
		PageClick:  bindNamedTool(host.runPageTool, "page_click"),
		PageInput:  bindNamedTool(host.runPageTool, "page_input"),
		PageSelect: bindNamedTool(host.runPageTool, "page_select"),
		PageScroll: bindNamedTool(host.runPageTool, "page_scroll"),
	}))
	registry.Register(toolapi.LiveUpdate, live.Tools(live.Actions{
		LiveUpdate: bindTool(host.runLiveUpdate),
	}))
	return registry
}

func bindTool(call func(runID, token string, args map[string]any) (string, bool)) toolapi.Handler {
	return func(_ context.Context, invocation toolapi.Invocation) (string, bool) {
		return call(invocation.RunID, invocation.Token, invocation.Arguments)
	}
}

func bindNamedTool(call func(runID, token, name string, args map[string]any) (string, bool), name toolapi.ToolName) toolapi.Handler {
	return func(_ context.Context, invocation toolapi.Invocation) (string, bool) {
		return call(invocation.RunID, invocation.Token, string(name), invocation.Arguments)
	}
}

func (h *Host) bindStructuredGetter(tool, name string) toolapi.Handler {
	get := structuredGetter(tool, name)
	return func(_ context.Context, invocation toolapi.Invocation) (string, bool) {
		return get(h, invocation.RunID, invocation.Token, invocation.Arguments)
	}
}
