// Package httpapi serves credential device login in the installation.
package httpapi

import (
	"github.com/gin-gonic/gin"

	deviceapi "github.com/cocofhu/grasp/plugins/agent/credentials/api/device"
	auditapi "github.com/cocofhu/grasp/plugins/identity/audit/api"
)

// Transport provides shared HTTP behavior for credential requests.
type Transport struct {
	Owner                func(*gin.Context) string
	RecordAudit          func(*gin.Context, auditapi.Record)
	WriteError           func(*gin.Context, error)
	WriteCredentialError func(*gin.Context, error)
	InvalidBody          error
}

// RegisterDeviceRoutes adds GitHub and Codex device login to the session group.
func RegisterDeviceRoutes(api gin.IRoutes, transport Transport, github deviceapi.GitHubDeviceFlow, codex deviceapi.CodexDeviceFlow) {
	h := deviceHandlers{Transport: transport, github: github, codex: codex}
	api.GET("/installation/credentials/github/device", h.githubDeviceStatus)
	api.POST("/installation/credentials/github/device", h.startGitHubDevice)
	api.POST("/installation/credentials/github/device/:sessionId/poll", h.pollGitHubDevice)
	api.DELETE("/installation/credentials/github/device/:sessionId", h.cancelGitHubDevice)
	api.GET("/installation/credentials/codex/device", h.codexDeviceStatus)
	api.POST("/installation/credentials/codex/device", h.startCodexDevice)
	api.POST("/installation/credentials/codex/device/:sessionId/poll", h.pollCodexDevice)
	api.DELETE("/installation/credentials/codex/device/:sessionId", h.cancelCodexDevice)
}

type deviceHandlers struct {
	Transport
	github deviceapi.GitHubDeviceFlow
	codex  deviceapi.CodexDeviceFlow
}
