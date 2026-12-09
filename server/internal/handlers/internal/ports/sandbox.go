package ports

import (
	"context"

	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	sandboxrecord "github.com/cocofhu/grasp/internal/sandbox/record"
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
	RunsIdleReclaimExempt(runIDs []string) map[string]bool
	SandboxViewForRunNode(ctx context.Context, runID string, nodeID string) (*sandboxapi.View, error)
}

// SandboxCommands controls the lifetime and availability of sandbox guests.
type SandboxCommands interface {
	CleanupIdle(ctx context.Context) (destroyed int, skipped int)
	Destroy(ctx context.Context, id uint) error
	EnsureRunning(ctx context.Context, id uint) (*sandboxgw.Sandbox, bool, error)
	EnsureRunningByName(ctx context.Context, name string) error
	SetRunKeepAlive(runID string, on bool) error
	Stop(ctx context.Context, id uint) error
}

// SandboxConnections opens and resolves sandbox data-plane connections.
type SandboxConnections interface {
	ACPUpstream(ctx context.Context, id uint) (string, error)
	ChatModelSettings(ctx context.Context, id uint, chat ...string) (sandboxgw.ChatModelSettings, error)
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
	NodeSandboxLog(ctx context.Context, runID string, nodeID string) (content string, live bool, err error)
	RunSandboxLogs(runID string) []sandboxapi.ArchivedLog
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
