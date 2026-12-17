package sandboxops

import (
	"github.com/cocofhu/grasp/internal/clicatalog"
	"github.com/cocofhu/grasp/internal/envauth"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/modelrouting"
	"github.com/cocofhu/grasp/internal/runtime"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
)

// residentMCP resolves the MCP servers of a session resident. Launch and
// reconnect must expose the same servers to the session and the config home.
func residentMCP(agentMCP []sandbox.MCPServerSpec, agentEnv map[string]string, credentialReferences func() map[string]string, platform []sandbox.MCPServerSpec) []sandbox.MCPServerSpec {
	vars := runtime.MergeEnvIntoTemplateVars(nil, envauth.StripSecretEnvKeys(agentEnv))
	if credentialReferences != nil {
		// Credential references are scoped to user-authored MCP templates. Keep
		// them out of vars so the ordinary sandbox environment never receives
		// these values as global keys.
		vars = runtime.MergeEnvIntoTemplateVars(credentialReferences(), vars)
	}
	specs := FilterAgentMCP(ResolveAgentMCP(agentMCP, vars))
	specs = append(specs, platform...)
	return dedupeMCPByName(specs)
}

// residentConfigHome holds everything that shapes a session resident's config
// home. A fresh launch and a reconnect rebuild must derive the same tree.
type residentConfigHome struct {
	Backend       modelrouting.Backend
	WorkDir       string
	SharedWorkDir string
	Language      lang.Tag
	MCP           []sandbox.MCPServerSpec
	Workflow      bool
	// Settings is the CodeBuddy settings.json overlay derived from the launch
	// environment. A reconnect must pass the same overlay: the rebuilt tree
	// replaces the live settings.json.
	Settings map[string]any
}

func (h residentConfigHome) spec() sandbox.ConfigHomeSpec {
	backend := runtime.NormalizeBackend(string(h.Backend))
	return sandbox.ConfigHomeSpec{
		BaseWorkDirSrc:   h.SharedWorkDir,
		WorkDirSrc:       h.WorkDir,
		Language:         h.Language,
		IncludeGraspTool: HasGraspToolSpec(h.MCP),
		// Solo and workflows share the resident but expose different tools.
		OmitOutcomeRule:         !h.Workflow,
		OmitWorkflowHistoryRule: !h.Workflow,
		MCP:                     h.MCP,
		OpenCode:                backend == modelrouting.BackendOpenCode,
		Codex:                   backend == modelrouting.BackendCodex,
		DeepSeekHarness:         backend == modelrouting.BackendDeepSeekHarness,
		MemoryFile:              clicatalog.MemoryFile(backend),
		Settings:                h.Settings,
	}
}

// buildResidentConfigHome materializes the config home for a session resident.
func buildResidentConfigHome(h residentConfigHome) (string, error) {
	return sandbox.BuildConfigHome(h.spec())
}
