package ports

import (
	"context"

	"github.com/cocofhu/grasp/plugins/http/mount"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	sandboxops "github.com/cocofhu/grasp/plugins/sandbox/manager"
	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
)

// Sandbox serves sandbox connections, observations, and lifecycle commands.
type Sandbox interface {
	SandboxCatalog
	SandboxCommands
	SandboxConnections
	mount.SandboxDesktop
	SandboxLogs
	SandboxActivity
}

// SandboxCatalog reads sandbox records and admission state.
type SandboxCatalog interface {
	Capacity() (sandboxapi.Capacity, error)
	ConnectionRecord(ctx context.Context, id uint, owner string) (*sandboxapi.ConnectionRecord, error)
	GetView(ctx context.Context, id uint) (*sandboxops.ResidentView, error)
	ListOwned(ctx context.Context, owner string) ([]sandboxapi.View, error)
}

// SandboxCommands controls the lifetime and availability of sandbox guests.
type SandboxCommands interface {
	CreateDoctorSandbox(ctx context.Context) (string, error)
	DestroyDoctorSandbox(ctx context.Context, name string) error
	SetKeepAlive(ctx context.Context, id uint, on bool) error
	Wake(ctx context.Context, id uint) error
	CleanupIdle(ctx context.Context, owner string) (sandboxapi.CleanupResult, error)
	EnsureRunning(ctx context.Context, id uint) (*gateway.Sandbox, bool, error)
	EnsureRunningByName(ctx context.Context, name string) error
	Stop(ctx context.Context, id uint) error
}

// SandboxConnections opens and resolves sandbox data-plane connections.
type SandboxConnections interface {
	IDEUpstream(ctx context.Context, id uint, owner string) (gateway.IDEDialer, string, error)
	Manager() *gateway.Manager
	ProjectShellTarget(ctx context.Context, owner, project string) (*sandboxapi.ConnectionRecord, error)
	AcquireTerminal(ctx context.Context, id uint, owner, location, allocation string) (*gateway.SSHTerminal, func(), error)
}

// SandboxLogs reads live and archived sandbox logs.
type SandboxLogs interface {
	SandboxLogByID(ctx context.Context, id uint) (content string, live bool, err error)
}

// SandboxActivity records activity on a sandbox guest.
type SandboxActivity interface {
	TouchActivity(id uint)
	TouchActivityByName(name string)
}
