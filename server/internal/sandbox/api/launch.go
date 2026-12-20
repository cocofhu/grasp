package api

import (
	"github.com/cocofhu/grasp/internal/clicatalog"
	"github.com/cocofhu/grasp/internal/gateway"
)

// PreparedLaunch holds one conversation configuration until its worker accepts it.
type PreparedLaunch struct {
	Spec                            gateway.Spec
	MCP                             []gateway.MCPServerSpec
	Backend                         clicatalog.Backend
	CodexCredentialID, CodexVersion string
}
