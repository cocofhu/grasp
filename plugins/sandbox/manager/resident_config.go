package sandboxops

import (
	"crypto/sha256"
	"encoding/hex"
	"maps"
	"slices"

	"github.com/cocofhu/grasp/plugins/agent/api/grants"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/profile"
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
	if caps != nil && slices.ContainsFunc(caps.Tools, grants.IsGrantable) {
		specs = append(specs, gateway.PlatformMCP())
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

// bindDesktopChat gives the built-in stdio servers the same opaque
// coordination key across reconnects. It confers no access to the sandbox.
func bindDesktopChat(specs []gateway.MCPServerSpec, chatID string) []gateway.MCPServerSpec {
	if chatID == "" {
		return specs
	}
	const desktopMCP, browserMCP = "mcp", "browser-mcp"
	key := sha256.Sum256([]byte(chatID))
	blender, _ := profile.MCPPresetServer(profile.MCPPresetBlender)
	out := gateway.FollowBrowserMCP(specs)
	for i, m := range out {
		// Use the existing stdio proxy entry point so running sandboxes
		// with a previous runtime can still launch the Blender preset.
		if m.URL == "" && m.Command == blender.Command && len(m.Args) == 0 &&
			m.Env["BLENDER_MCP_HOST"] == blender.Env["BLENDER_MCP_HOST"] && m.Env["BLENDER_MCP_PORT"] == profile.BlenderMCPPort {
			m.Args = []string{browserMCP, "--", m.Command}
			m.Command = grants.GraspDesktopBin
			out[i] = m
		}
		if m.Command != grants.GraspDesktopBin || len(m.Args) == 0 || (m.Args[0] != desktopMCP && m.Args[0] != browserMCP) {
			continue
		}
		env := make(map[string]string, len(m.Env))
		maps.Copy(env, m.Env)
		env["GRASP_DESKTOP_CHAT"] = hex.EncodeToString(key[:])
		out[i].Env = env
	}
	return out
}
