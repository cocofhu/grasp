package confighome

import (
	"path"
	"strings"

	"github.com/cocofhu/grasp/internal/agentcapabilities"
)

// browserMCPName is the built-in browser MCP server name.
const browserMCPName = "chrome-devtools"

// FollowBrowserMCP launches stdio browser tools through the desktop proxy.
// Passing the command and arguments directly preserves the tool's argv.
func FollowBrowserMCP(specs []MCPServerSpec) []MCPServerSpec {
	out := make([]MCPServerSpec, len(specs))
	copy(out, specs)
	for i, s := range out {
		if !isBrowserMCP(s) {
			continue
		}
		args := append([]string{"browser-mcp", "--", s.Command}, s.Args...)
		out[i].Command, out[i].Args = agentcapabilities.GraspDesktopBin, args
	}
	return out
}

func isBrowserMCP(s MCPServerSpec) bool {
	if s.URL != "" || s.Command == "" {
		return false
	}
	if s.Command == agentcapabilities.GraspDesktopBin {
		return false
	}
	return strings.TrimSpace(s.Name) == browserMCPName || path.Base(s.Command) == "chrome-devtools-mcp"
}
