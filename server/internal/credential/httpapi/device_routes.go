// Package httpapi serves credential device login in the workspace.
package httpapi

import (
	auditapi "github.com/cocofhu/grasp/internal/audit/api"
	deviceapi "github.com/cocofhu/grasp/internal/credential/api/device"

	"github.com/gin-gonic/gin"
)

// DeviceConfig connects credential services to workspace sessions, auditing, and API errors.
type DeviceConfig struct {
	GitHub               func() deviceapi.GitHubDeviceFlow
	Codex                func() deviceapi.CodexDeviceFlow
	Owner                func(*gin.Context) string
	RecordAudit          func(*gin.Context, auditapi.Record)
	WriteError           func(*gin.Context, error)
	WriteCredentialError func(*gin.Context, error)
	InvalidBody          error
}

// RegisterDeviceRoutes adds GitHub and Codex device login to the session group.
func RegisterDeviceRoutes(api gin.IRoutes, cfg DeviceConfig) {
	h := deviceHandlers{cfg}
	api.GET("/workspace/credentials/github/device", h.githubDeviceStatus)
	api.POST("/workspace/credentials/github/device", h.startGitHubDevice)
	api.POST("/workspace/credentials/github/device/:sessionId/poll", h.pollGitHubDevice)
	api.DELETE("/workspace/credentials/github/device/:sessionId", h.cancelGitHubDevice)
	api.GET("/workspace/credentials/codex/device", h.codexDeviceStatus)
	api.POST("/workspace/credentials/codex/device", h.startCodexDevice)
	api.POST("/workspace/credentials/codex/device/:sessionId/poll", h.pollCodexDevice)
	api.DELETE("/workspace/credentials/codex/device/:sessionId", h.cancelCodexDevice)
}

type deviceHandlers struct{ DeviceConfig }
