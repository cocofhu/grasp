package sandboxops

import (
	"net/url"
	"strings"

	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/internal/runtime"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
)

// PlatformMCP builds the authenticated endpoint for one authorized conversation.
func PlatformMCP(endpoint, sessionID, token string) []sandbox.MCPServerSpec {
	base := strings.TrimRight(config.ResolveMCPAdvertise(endpoint), "/")
	if base == "" || sessionID == "" || token == "" {
		return nil
	}
	return []sandbox.MCPServerSpec{{
		Name:    sandbox.GraspToolMCP,
		URL:     base + "/mcp/sessions/" + url.PathEscape(sessionID),
		Headers: map[string]string{"Authorization": "Bearer " + token},
	}}
}

func ResolveAgentMCP(in []sandbox.MCPServerSpec, vars map[string]string) []sandbox.MCPServerSpec {
	if len(in) == 0 {
		return nil
	}
	out := make([]sandbox.MCPServerSpec, 0, len(in))
	for _, m := range in {
		if m.Name == "" {
			continue
		}
		url := config.RewriteMisconfiguredMCPAdvertise(runtime.SubstVars(m.URL, vars))
		cmd := runtime.SubstVars(m.Command, vars)
		if url == "" && cmd == "" {
			continue
		}
		out = append(out, sandbox.MCPServerSpec{
			Name:    m.Name,
			URL:     url,
			Headers: runtime.SubstMap(m.Headers, vars),
			Command: cmd,
			Args:    runtime.SubstSlice(m.Args, vars),
			Env:     runtime.SubstMap(m.Env, vars),
		})
	}
	return out
}

// FilterAgentMCP drops grasp-tool entries so they are not
// double-injected from Agent mcp[] when the platform appends its endpoint.
func FilterAgentMCP(in []sandbox.MCPServerSpec) []sandbox.MCPServerSpec {
	if len(in) == 0 {
		return nil
	}
	out := make([]sandbox.MCPServerSpec, 0, len(in))
	for _, sp := range in {
		name := strings.ToLower(strings.TrimSpace(sp.Name))
		if name == sandbox.GraspToolMCP || strings.Contains(sp.URL, "/mcp/sessions/") {
			continue
		}
		out = append(out, sp)
	}
	return out
}

func dedupeMCPByName(in []sandbox.MCPServerSpec) []sandbox.MCPServerSpec {
	seen := map[string]bool{}
	out := make([]sandbox.MCPServerSpec, 0, len(in))
	for _, sp := range in {
		n := strings.ToLower(strings.TrimSpace(sp.Name))
		if n == "" || seen[n] {
			continue
		}
		seen[n] = true
		out = append(out, sp)
	}
	return out
}
