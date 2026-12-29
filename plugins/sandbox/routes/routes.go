// Package routes owns the sandbox HTTP endpoints.
package routes

import (
	"github.com/gin-gonic/gin"
)

type Groups interface {
	Authenticated() *gin.RouterGroup
}

type ConsoleHandlers interface {
	ProjectSandboxAccess(*gin.Context)
	SandboxLog(*gin.Context)
	SandboxTerminal(*gin.Context)
}

type SandboxHandlers interface {
	CleanupSandboxes(*gin.Context)
	GetSandbox(*gin.Context)
	ListSandboxes(*gin.Context)
	SandboxCapacity(*gin.Context)
	SetSandboxKeepAlive(*gin.Context)
	StopSandbox(*gin.Context)
	WakeSandbox(*gin.Context)
}

type Handlers interface {
	ConsoleHandlers
	SandboxHandlers
}

func Mount(g Groups, h Handlers) {
	api := g.Authenticated()
	api.GET("/sandboxes", h.ListSandboxes)
	api.GET("/sandboxes/capacity", h.SandboxCapacity)
	api.POST("/sandboxes/cleanup", h.CleanupSandboxes)
	sandbox := api.Group("/sandboxes/:id", h.ProjectSandboxAccess)
	sandbox.GET("", h.GetSandbox)
	sandbox.POST("/stop", h.StopSandbox)
	sandbox.POST("/wake", h.WakeSandbox)
	sandbox.PUT("/keep-alive", h.SetSandboxKeepAlive)
	// The terminal verifies a distinct, project-scoped execution grant.
	// Keep all other sandbox operations behind the owner check.
	api.GET("/sandboxes/:id/terminal", h.SandboxTerminal)
	sandbox.GET("/log", h.SandboxLog)
}
