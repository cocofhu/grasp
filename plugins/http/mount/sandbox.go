package mount

import (
	"context"

	"github.com/gin-gonic/gin"

	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
)

// SandboxDesktop reads and updates a sandbox desktop.
type SandboxDesktop interface {
	CanWriteClipboard(ctx context.Context, row *sandboxapi.ConnectionRecord, owner string) bool
	DesktopClipboardState(ctx context.Context, id uint, session *gateway.BridgeSession, after gateway.DesktopClipboardState) (gateway.DesktopClipboardState, error)
	DesktopStatus(ctx context.Context, id uint) (gateway.DesktopStatus, error)
	SetDesktopClipboard(ctx context.Context, id uint, session *gateway.BridgeSession, text string) (gateway.DesktopClipboardState, error)
	SetDesktopControl(ctx context.Context, id uint, holder string, client string) (gateway.DesktopStatus, error)
}

// SandboxAccess supplies the HTTP session and transport checks for guest connections.
type SandboxAccess struct {
	Sbx interface {
		SandboxDesktop
		Manager() *gateway.Manager
		ConnectionRecord(context.Context, uint, string) (*sandboxapi.ConnectionRecord, error)
		EnsureRunning(context.Context, uint) (*gateway.Sandbox, bool, error)
		TouchActivity(uint)
	}
	RequireSession         func(*gin.Context) bool
	User                   func(*gin.Context) (string, bool)
	Username               func(*gin.Context) string
	ParseUintParam         func(*gin.Context, string) (uint, bool)
	WriteError             func(*gin.Context, error)
	InvalidBody, InvalidID error
}
