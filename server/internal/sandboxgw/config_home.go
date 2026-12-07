package sandboxgw

import "github.com/cocofhu/grasp/internal/sandboxgw/confighome"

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

const GraspDesktopBin = confighome.GraspDesktopBin

// BuildConfigHome assembles the Agent configuration in the gateway's work directory.
func BuildConfigHome(spec ConfigHomeSpec) (string, error) {
	return confighome.Build(HomeBaseDir, spec)
}

func FollowBrowserMCP(specs []MCPServerSpec) []MCPServerSpec {
	return confighome.FollowBrowserMCP(specs)
}
