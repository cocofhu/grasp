package mcp

import (
	"strings"

	"github.com/cocofhu/grasp/internal/agentcapabilities"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
)

// PageArtifactName is the reserved single-file HTML page product.
const PageArtifactName = "page.html"

// ProductSchema is the MCP protocol of one structured product: the reserved
// artifact it lives in and the tool that writes it (empty for page.html, which
// is written through write_artifact).
type ProductSchema struct {
	Name         string
	ArtifactName string
	SetTool      string
}

var productSchemas = []ProductSchema{
	{models.SchemaClarifiedRequirement, ClarifiedRequirementArtifactName, "set_clarified_requirement"},
	{models.SchemaPlan, PlanArtifactName, "set_plan"},
	{models.SchemaResearch, ResearchArtifactName, "set_research"},
	{models.SchemaRootCause, RootCauseArtifactName, "set_root_cause"},
	{models.SchemaImplementationResult, ImplementationResultArtifactName, "set_implementation_result"},
	{models.SchemaTestResult, TestResultArtifactName, "set_test_result"},
	{models.SchemaReview, ReviewArtifactName, "set_review"},
	{models.SchemaMergeRequest, MergeRequestArtifactName, "set_merge_request"},
	{models.SchemaPreflight, PreflightArtifactName, "set_preflight"},
	{models.SchemaPage, PageArtifactName, ""},
}

// ProductSchemas returns every product schema in declaration order.
func ProductSchemas() []ProductSchema {
	return append([]ProductSchema(nil), productSchemas...)
}

// ProductSchemaByName looks a schema up by its name.
func ProductSchemaByName(name string) (ProductSchema, bool) {
	for _, s := range productSchemas {
		if s.Name == name {
			return s, true
		}
	}
	return ProductSchema{}, false
}

func schemaForSetTool(tool string) (ProductSchema, bool) {
	for _, s := range productSchemas {
		if s.SetTool != "" && s.SetTool == tool {
			return s, true
		}
	}
	return ProductSchema{}, false
}

// toolAllowed is the sole capability gate for grantable and set_* tools.
func toolAllowed(caps *models.AgentCapabilities, tool string) bool {
	for _, t := range agentcapabilities.GrantableTools {
		if t == tool {
			return caps.HasTool(tool)
		}
	}
	if s, ok := schemaForSetTool(tool); ok {
		return caps.WritesSchema(s.Name)
	}
	return false
}

// toolListed reports whether tools/list carries a tool for caps: grantable and
// set_* tools only when allowed, every other tool always.
func toolListed(caps *models.AgentCapabilities, tool string) bool {
	if tool == models.ToolAskQuestion && caps.ReviewEnabled() {
		return true
	}
	for _, t := range agentcapabilities.GrantableTools {
		if t == tool {
			return toolAllowed(caps, tool)
		}
	}
	if _, ok := schemaForSetTool(tool); ok {
		return toolAllowed(caps, tool)
	}
	return true
}

// readAllowed reports whether the active Agent may read an artifact: declared
// reads and its own writes. Outside an Agent node (no active node) and within
// a Solo sandbox's own namespace, reads are unrestricted.
func (h *Host) readAllowed(runID, token, name string) bool {
	name = strings.TrimSpace(name)
	active := h.ActiveNode(runID)
	if active == "" || strings.HasPrefix(runID, models.SoloArtifactRunPrefix) {
		return true
	}
	caps := h.ActiveCaps(runID)
	if caps.CanRead(name) || name == NodeOutcomeArtifactName {
		return true
	}
	return h.artifactWriterNode(runID, token, name) == active
}

func (h *Host) readDeniedMsg(runID, tool, name string) string {
	return h.text(runID, prompts.McpReadDenied, prompts.Args{"Tool": tool, "Name": name})
}

func (h *Host) toolDeniedMsg(runID, tool string) string {
	if s, ok := schemaForSetTool(tool); ok {
		return h.text(runID, prompts.McpToolDeniedProduct, prompts.Args{"Tool": tool, "Product": s.Name})
	}
	return h.text(runID, prompts.McpToolDenied, prompts.Args{"Tool": tool})
}
