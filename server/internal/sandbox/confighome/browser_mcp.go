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

// browserMCPLaunch starts the browser MCP behind grasp-desktop's browser-mcp
// proxy, which keeps the agent's tab in front of the user. Runtime bundles
// older than the proxy fail the check and run the MCP directly.
const browserMCPLaunch = `b=` + GraspDesktopBin + `; if "$b" browser-mcp --check >/dev/null 2>&1; then exec "$b" browser-mcp -- "$@"; fi; exec "$@"`

// FollowBrowserMCP returns specs with the stdio browser MCP launched through
// browserMCPLaunch. Other servers are unchanged.
func FollowBrowserMCP(specs []MCPServerSpec) []MCPServerSpec {
	out := make([]MCPServerSpec, len(specs))
	copy(out, specs)
	for i, s := range out {
		if !isBrowserMCP(s) {
			continue
		}
		args := append([]string{"-c", browserMCPLaunch, "grasp-browser-mcp", s.Command}, s.Args...)
		out[i].Command, out[i].Args = "/bin/sh", args
	}
	return out
}

func isBrowserMCP(s MCPServerSpec) bool {
	if s.URL != "" || s.Command == "" {
		return false
	}
	if s.Command == "/bin/sh" && len(s.Args) > 1 && s.Args[1] == browserMCPLaunch {
		return false
	}
	return strings.TrimSpace(s.Name) == browserMCPName || path.Base(s.Command) == "chrome-devtools-mcp"
}
