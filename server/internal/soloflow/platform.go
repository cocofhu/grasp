package soloflow

import (
	"net/url"
	"strings"

	"github.com/cocofhu/grasp/internal/agentcatalog"
	"github.com/cocofhu/grasp/internal/config"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
)

func PlatformMCP(endpoint, sessionID, token string) []sandbox.MCPServerSpec {
	base := strings.TrimRight(config.ResolveMCPAdvertise(endpoint), "/")
	if base == "" || sessionID == "" || token == "" {
		return nil
	}
	return []sandbox.MCPServerSpec{{Name: agentcatalog.GraspToolMCP, URL: base + "/mcp/sessions/" + url.PathEscape(sessionID), Headers: map[string]string{"Authorization": "Bearer " + token}}}
}
