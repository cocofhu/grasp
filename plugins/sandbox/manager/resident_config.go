package sandboxops

import (
	"github.com/cocofhu/grasp/plugins/agent/api/grants"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	"github.com/cocofhu/grasp/plugins/agent/credentials/api/envauth"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/runtime"
)

// residentMCP resolves the MCP servers of a session resident. Launch and
// reconnect must expose the same servers to the session and the config home.
func residentMCP(agentMCP []gateway.MCPServerSpec, agentEnv map[string]string, credentialReferences func() map[string]string, caps *grants.AgentCapabilities) []gateway.MCPServerSpec {
	vars := runtime.MergeEnvIntoTemplateVars(nil, envauth.StripSecretEnvKeys(agentEnv))
	if credentialReferences != nil {
		// Credential references are scoped to user-authored MCP templates. Keep
		// them out of vars so the ordinary sandbox environment never receives
		// these values as global keys.
		vars = runtime.MergeEnvIntoTemplateVars(credentialReferences(), vars)
	}
	specs := FilterAgentMCP(ResolveAgentMCP(agentMCP, vars))
	if caps != nil {
		for _, name := range caps.Tools {
			if grants.IsGrantable(name) {
				specs = append(specs, gateway.PlatformMCP())
				break
			}
		}
	}
	return dedupeMCPByName(specs)
}

// residentConfigHome holds everything that shapes a session resident's config
// home. A fresh launch and a reconnect rebuild must derive the same tree.
type residentConfigHome struct {
	Backend       clicatalog.Backend
	WorkDir       string
	SharedWorkDir string
	MCP           []gateway.MCPServerSpec
	// Settings is the CodeBuddy settings.json overlay derived from the launch
	// environment. A reconnect must pass the same overlay: the rebuilt tree
	// replaces the live settings.json.
	Settings map[string]any
}

func (h residentConfigHome) spec() gateway.ConfigHomeSpec {
	backend := runtime.NormalizeBackend(string(h.Backend))
	return gateway.ConfigHomeSpec{
		BaseWorkDirSrc:  h.SharedWorkDir,
		WorkDirSrc:      h.WorkDir,
		MCP:             h.MCP,
		OpenCode:        backend == clicatalog.BackendOpenCode,
		Codex:           backend == clicatalog.BackendCodex,
		DeepSeekHarness: backend == clicatalog.BackendDeepSeekHarness,
		Settings:        h.Settings,
	}
}

// buildResidentConfigHome materializes the config home for a session resident.
func buildResidentConfigHome(h residentConfigHome) (string, error) {
	return gateway.BuildConfigHome(h.spec())
}
