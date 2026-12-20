package sandboxops

import (
	"net/url"
	"strings"

	"github.com/cocofhu/grasp/internal/agentcapabilities"
	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/internal/gateway"
	"github.com/cocofhu/grasp/internal/runtime"
)

// PlatformMCP builds the authenticated endpoint for one authorized conversation.
func PlatformMCP(endpoint, sessionID, token string) []gateway.MCPServerSpec {
	base := strings.TrimRight(config.ResolveMCPAdvertise(endpoint), "/")
	if base == "" || sessionID == "" || token == "" {
		return nil
	}
	return []gateway.MCPServerSpec{{
		Name:    agentcapabilities.GraspToolMCP,
		URL:     base + "/mcp/sessions/" + url.PathEscape(sessionID),
		Headers: map[string]string{"Authorization": "Bearer " + token},
	}}
}

func ResolveAgentMCP(in []gateway.MCPServerSpec, vars map[string]string) []gateway.MCPServerSpec {
	if len(in) == 0 {
		return nil
	}
	out := make([]gateway.MCPServerSpec, 0, len(in))
	for _, m := range in {
		if m.Name == "" {
			continue
		}
		url := config.RewriteMisconfiguredMCPAdvertise(runtime.SubstVars(m.URL, vars))
		cmd := runtime.SubstVars(m.Command, vars)
		if url == "" && cmd == "" {
			continue
		}
		out = append(out, gateway.MCPServerSpec{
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
func FilterAgentMCP(in []gateway.MCPServerSpec) []gateway.MCPServerSpec {
	if len(in) == 0 {
		return nil
	}
	out := make([]gateway.MCPServerSpec, 0, len(in))
	for _, sp := range in {
		name := strings.ToLower(strings.TrimSpace(sp.Name))
		if name == agentcapabilities.GraspToolMCP || strings.Contains(sp.URL, "/mcp/sessions/") {
			continue
		}
		out = append(out, sp)
	}
	return out
}

func dedupeMCPByName(in []gateway.MCPServerSpec) []gateway.MCPServerSpec {
	seen := map[string]bool{}
	out := make([]gateway.MCPServerSpec, 0, len(in))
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
