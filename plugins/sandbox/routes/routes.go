// Package routes owns the sandbox HTTP endpoints.
package routes

import (
	"github.com/gin-gonic/gin"
)

type Groups interface {
	Authenticated() *gin.RouterGroup
}

type DesktopHandlers interface {
	ProjectSandboxAccess(*gin.Context)
	SandboxDesktopClipboard(*gin.Context)
	SandboxDesktopControl(*gin.Context)
	SandboxDesktopStatus(*gin.Context)
	SandboxLog(*gin.Context)
	SandboxTerminal(*gin.Context)
}

type SandboxHandlers interface {
	GetSSHGateway(*gin.Context)
	CleanupSandboxes(*gin.Context)
	GetSandbox(*gin.Context)
	ListSandboxes(*gin.Context)
	SandboxCapacity(*gin.Context)
	SetSandboxKeepAlive(*gin.Context)
	StopSandbox(*gin.Context)
	WakeSandbox(*gin.Context)
}

type Handlers interface {
	DesktopHandlers
	SandboxHandlers
}

func Mount(g Groups, h Handlers) {
	api := g.Authenticated()
	api.GET("/ssh-gateway", h.GetSSHGateway)
	api.GET("/sandboxes", h.ListSandboxes)
	api.GET("/sandboxes/capacity", h.SandboxCapacity)
	api.POST("/sandboxes/cleanup", h.CleanupSandboxes)
	sandbox := api.Group("/sandboxes/:id", h.ProjectSandboxAccess)
	sandbox.GET("", h.GetSandbox)
	sandbox.POST("/stop", h.StopSandbox)
	sandbox.POST("/wake", h.WakeSandbox)
	sandbox.PUT("/keep-alive", h.SetSandboxKeepAlive)
	sandbox.GET("/terminal", h.SandboxTerminal)
	sandbox.GET("/log", h.SandboxLog)
	sandbox.GET("/desktop", h.SandboxDesktopStatus)
	sandbox.PUT("/desktop/control", h.SandboxDesktopControl)
	sandbox.GET("/desktop/clipboard", h.SandboxDesktopClipboard)
	sandbox.PUT("/desktop/clipboard", h.SandboxDesktopClipboard)
}
