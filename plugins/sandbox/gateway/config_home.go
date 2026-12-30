package gateway

import (
	"github.com/cocofhu/grasp/plugins/agent/api/grants"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/confighome"
)

// HomeBaseDir is the host base directory under which BuildConfigHome
// materializes per-sandbox config-home trees. Empty = OS temp dir.
//
// Set once at startup (from config.Sandbox.WorkDir). On the DinD deployment it
// MUST resolve to a volume mounted at the same path in both this process's
// container and the DinD daemon's container, because `docker run -v` resolves
// the bind-mount source from the daemon's filesystem, not ours.
var HomeBaseDir string

type (
	ConfigHomeSpec = confighome.ConfigHomeSpec
	MCPServerSpec  = confighome.MCPServerSpec
)

// BuildConfigHome assembles an Agent's bind-mounted configuration directory
// under HomeBaseDir. The caller removes the returned directory after use.
func BuildConfigHome(spec ConfigHomeSpec) (string, error) {
	return confighome.Build(HomeBaseDir, spec)
}

// FollowBrowserMCP wraps the Chrome DevTools stdio launcher to keep the Agent's
// active tab visible in the sandbox browser.
func FollowBrowserMCP(specs []MCPServerSpec) []MCPServerSpec {
	return confighome.FollowBrowserMCP(specs)
}

// PlatformMCP supplies the fallback transport for clients without turn-scoped tools.
func PlatformMCP() MCPServerSpec {
	return MCPServerSpec{Name: grants.GraspToolMCP, Command: "grasp-runner", Args: []string{"mcp", "--stdio"}}
}
