package sandboxops

import (
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	sandboxrecord "github.com/cocofhu/grasp/internal/sandbox/record"
)

// SandboxView is the API shape: the persisted record plus live-derived flags.
type SandboxView struct {
	sandboxrecord.
		Resident
	ContainerStatus models.SandboxObservationStatus `json:"containerStatus"`
	Busy            bool                            `json:"busy"`
	Connected       bool                            `json:"connected"`
	HasCodeServer   bool                            `json:"hasCodeServer"`
	HasACP          bool                            `json:"hasAcp"`
	// Password is the sandbox Token also injected as ROOT_PASSWORD /
	// ACP_BRIDGE_PASSWORD. Exposed so operators can log into
	// code-server / ACP when opening the published host:port directly
	// (remote-dev Environment.password parity). Empty when unset.
	Password string `json:"password,omitempty"`
	// Endpoints are user-visible host:port addresses. GetView only returns
	// session/ide/ssh; CDP/noVNC (9222/6080) are internal and never included.
	// List leaves this nil so JSON omits the field.
	Endpoints         map[string]string `json:"endpoints,omitempty"`
	EndpointTransport string            `json:"endpointTransport,omitempty"`
}

// PublicView projects the public fields of the sandbox record and its live status.
func (v SandboxView) PublicView() sandboxapi.View {
	return sandboxapi.View{
		ID: v.ID, ProjectID: v.ProjectID, ProjectOwner: v.ProjectOwner, Name: v.Name, Profile: v.Profile, Purpose: string(v.Purpose), Status: string(v.Status),
		RepoURL: v.RepoURL, Error: v.Error,
		LastActiveAt: v.LastActiveAt, ModelActiveAt: v.ModelActiveAt, RecoveryKind: string(v.RecoveryKind),
		CleanupPending: v.CleanupPending, DestroyAt: v.DestroyAt, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt,
		ContainerStatus: string(v.ContainerStatus), Busy: v.Busy, Connected: v.Connected,
		HasCodeServer: v.HasCodeServer, HasACP: v.HasACP, Password: v.Password,
		Endpoints: v.Endpoints, EndpointTransport: v.EndpointTransport,
	}
}

// ErrSandboxLimit rejects admission without changing any existing workload.
type ErrSandboxLimit struct{ Max int }

func (e ErrSandboxLimit) Error() string { return e.Text(lang.Default) }

// Text renders the limit in language l.
func (e ErrSandboxLimit) Text(l lang.Tag) string {
	return prompts.Text(l, prompts.ErrorsSandboxLimit, prompts.Args{"Max": e.Max})
}

func (e ErrSandboxLimit) Is(target error) bool { return target == sandboxapi.ErrCapacity }
