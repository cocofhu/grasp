package api

import (
	"github.com/cocofhu/grasp/internal/modelrouting"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
)

// PreparedLaunch retains the config home until the resident is replaced.
// A failed route change can restore the previous configuration and MCP setup.
type PreparedLaunch struct {
	Spec                            sandbox.Spec
	MCP                             []sandbox.MCPServerSpec
	Backend                         modelrouting.Backend
	ModelFingerprint                string
	CodexCredentialID, CodexVersion string
}
