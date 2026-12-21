package api

import (
	"net/http"

	"sandbox-gateway/internal/config"

	"github.com/gin-gonic/gin"
)

// gatewayDescription is the environment the gateway owns. Clients create with
// an empty image (or a declared profile) and never configure images themselves.
func gatewayDescription(cfg *config.Config) gin.H {
	stopMode, diskMode := "cold", "unlimited"
	switch cfg.Driver {
	case "kubernetes":
		diskMode = "pvc"
	case "e2b":
		stopMode, diskMode = "pause", "template-minimum-free"
	}
	profiles := cfg.EnvironmentProfiles()
	if profiles == nil {
		profiles = map[string]config.ProfileConfig{}
	}
	return gin.H{
		"version": 2, "driver": cfg.Driver,
		"defaultImage": cfg.DefaultImage(),
		"profiles":     profiles,
		"capabilities": gin.H{
			"stopMode":        stopMode,
			"diskMode":        diskMode,
			"guardedFileStop": cfg.Driver == "docker" || cfg.Driver == "kubernetes",
		},
	}
}

// gatewayCapabilities serves GET /api/v1/capabilities over an authenticated stream.
func gatewayCapabilities(cfg *config.Config) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.JSON(http.StatusOK, gatewayDescription(cfg))
	}
}
