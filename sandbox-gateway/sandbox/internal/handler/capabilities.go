package handler

import (
	"net/http"

	"backend/internal/agents"
	"backend/internal/desktop"
	"backend/internal/provider"
	"backend/internal/service"

	"github.com/gin-gonic/gin"
)

// Capabilities advertises the operations supported by this specific chat.
func Capabilities(bridge *service.Bridge) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.JSON(http.StatusOK, BuildCapabilities(bridge))
	}
}

// BuildCapabilities reads the live provider metadata and configuration paths.
func BuildCapabilities(bridge *service.Bridge) gin.H {
	b := agents.FromEnv()
	root := agents.ConfigRoot()
	agent := gin.H{"runtime": agents.RuntimeLabel(b)}
	tokenUsage := false
	var caps provider.Capabilities
	if bridge != nil {
		if p := bridge.Session(); p != nil {
			caps = p.Capabilities()
			info := p.Info()
			if info.Name != "" {
				agent["name"] = info.Name
			}
			if info.Version != "" {
				agent["version"] = info.Version
			}
			tokenUsage = p.ReportsUsage()
		}
	}

	return gin.H{
		"protocol": "wsp/1",
		"agent":    agent,
		"session": gin.H{
			"ws":         "/ws",
			"events":     "/api/events",
			"tokenUsage": tokenUsage,
			"steer":      caps.Steer,
			"resume":     caps.Resume,
		},
		"ide": gin.H{
			"codeServer": true,
		},
		"preview": gin.H{
			"vnc": true,
		},
		"desktop": gin.H{
			"available":   desktop.DefaultPaths().Available(),
			"statusPath":  "/api/desktop/status",
			"controlPath": "/api/desktop/control",
		},
		// Each worker reports paths relative to its own configuration root.
		"config": gin.H{
			"mcp":          gin.H{"path": root + "/mcp.json", "schema": "mcpServers"},
			"instructions": gin.H{"path": root + "/AGENTS.md"},
			"skills":       gin.H{"dir": root + "/skills"},
			"env":          gin.H{"via": "container-env"},
		},
	}
}
