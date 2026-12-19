package api

import (
	"github.com/cocofhu/grasp/internal/clicatalog"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
)

// PreparedLaunch holds one conversation configuration until its worker accepts it.
type PreparedLaunch struct {
	Spec                            sandbox.Spec
	MCP                             []sandbox.MCPServerSpec
	Backend                         clicatalog.Backend
	CodexCredentialID, CodexVersion string
}
