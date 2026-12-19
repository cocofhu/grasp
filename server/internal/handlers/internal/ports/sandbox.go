package ports

import (
	"context"

	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	sandboxrecord "github.com/cocofhu/grasp/internal/sandbox/api/record"
	"github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/sandboxops"
	changesapi "github.com/cocofhu/grasp/internal/workspacechanges/api"
)

// Sandbox serves sandbox connections, observations, and lifecycle commands.
type Sandbox interface {
	SandboxCatalog
	SandboxCommands
	SandboxConnections
	SandboxDesktop
	SandboxLogs
	SandboxWorkspace
	SandboxActivity
}

// SandboxCatalog reads sandbox records and admission state.
type SandboxCatalog interface {
	Capacity() (sandboxapi.Capacity, error)
	ConnectionRecord(id uint) (*sandboxapi.ConnectionRecord, error)
	GetView(ctx context.Context, id uint) (*sandboxops.SandboxView, error)
	List(ctx context.Context) ([]sandboxapi.View, error)
}

// SandboxCommands controls the lifetime and availability of sandbox guests.
type SandboxCommands interface {
	SetKeepAlive(ctx context.Context, id uint, on bool) error
	Wake(ctx context.Context, id uint) error
	CleanupIdle(ctx context.Context, owner string) (sandboxapi.CleanupResult, error)
	EnsureRunning(ctx context.Context, id uint) (*sandboxgw.Sandbox, bool, error)
	EnsureRunningByName(ctx context.Context, name string) error
	Stop(ctx context.Context, id uint) error
}

// SandboxConnections opens and resolves sandbox data-plane connections.
type SandboxConnections interface {
	ACPUpstream(ctx context.Context, id uint) (string, error)
	IDEUpstream(ctx context.Context, id uint) (string, error)
	Manager() *sandboxgw.Manager
	OpenTerminal(ctx context.Context, id uint) (*sandboxgw.SSHTerminal, error)
}

// SandboxDesktop reads and updates a sandbox desktop.
type SandboxDesktop interface {
	DesktopClipboardState(ctx context.Context, id uint, session *sandboxgw.BridgeSession, after sandboxgw.DesktopClipboardState) (sandboxgw.DesktopClipboardState, error)
	DesktopStatus(ctx context.Context, id uint) (sandboxgw.DesktopStatus, error)
	SetDesktopClipboard(ctx context.Context, id uint, session *sandboxgw.BridgeSession, text string) (sandboxgw.DesktopClipboardState, error)
	SetDesktopControl(ctx context.Context, id uint, holder string, client string) (sandboxgw.DesktopStatus, error)
}

// SandboxLogs reads live and archived sandbox logs.
type SandboxLogs interface {
	SandboxLogByID(ctx context.Context, id uint) (content string, live bool, err error)
}

// SandboxWorkspace refreshes and identifies a workspace for changes capture.
type SandboxWorkspace interface {
	RefreshWorkspaceChanges(ctx context.Context, scope changesapi.Scope, workspace string) error
	WorkspaceForChanges(ctx context.Context, scope changesapi.Scope, workspace string) (*sandboxrecord.WorkspaceResident, error)
}

// SandboxActivity records activity on a sandbox guest.
type SandboxActivity interface {
	TouchActivity(id uint)
	TouchActivityByName(name string)
}
