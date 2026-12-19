package confighome

import (
	"path"
	"strings"
)

// GraspDesktopBin is where the runtime bundle installs grasp-desktop inside a
// sandbox. Absolute so CLIs started without the profile PATH still find it.
const GraspDesktopBin = "/opt/grasp-runtime/current/bin/grasp-desktop"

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
		out[i].Command, out[i].Args = GraspDesktopBin, args
	}
	return out
}

func isBrowserMCP(s MCPServerSpec) bool {
	if s.URL != "" || s.Command == "" {
		return false
	}
	if s.Command == GraspDesktopBin {
		return false
	}
	return strings.TrimSpace(s.Name) == browserMCPName || path.Base(s.Command) == "chrome-devtools-mcp"
}
