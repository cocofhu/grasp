package sandboxops

import (
	"crypto/sha256"
	"encoding/hex"
	"maps"
	"slices"

	"github.com/cocofhu/grasp/plugins/agent/api/grants"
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
