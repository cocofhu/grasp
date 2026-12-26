// Package routes mounts authenticated desktop streams and control operations.
package routes

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"

	"github.com/cocofhu/grasp/plugins/desktop-browser/browser"
	"github.com/cocofhu/grasp/plugins/http/mount"
)

type Inputs struct {
	Browser func() *browser.Service `cap:"desktop-browser.service"`
}

type Host interface {
	ProjectSandboxAccess(*gin.Context)
	SandboxAccess() mount.SandboxAccess
}

type handlers struct {
	mount.SandboxAccess
	Inputs
}

// The project middleware authenticates the session and enforces workspace origin.
var upgrader = websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}

func Mount(g mount.Groups, host Host, in Inputs) {
	h := &handlers{host.SandboxAccess(), in}
	g.Public.GET("/sandbox-vnc/:sandboxId/ws", host.ProjectSandboxAccess, h.SandboxVNC)
	g.Public.GET("/sandbox-audio/:sandboxId/ws", host.ProjectSandboxAccess, h.SandboxAudio)
	api := g.Authenticated().Group("/sandboxes/:id/desktop", host.ProjectSandboxAccess)
	api.GET("", h.SandboxDesktopStatus)
	api.PUT("/control", h.SandboxDesktopControl)
	api.GET("/clipboard", h.SandboxDesktopClipboard)
	api.PUT("/clipboard", h.SandboxDesktopClipboard)
}
