package sandboxops

import (
	"errors"

	"github.com/cocofhu/grasp/internal/clicatalog"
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
		ID: v.ID, Name: v.Name, Profile: v.Profile, Purpose: string(v.Purpose), Status: string(v.Status),
		RepoURL: v.RepoURL, RunID: v.RunID, WorkflowID: v.WorkflowID, WorkflowName: v.WorkflowName,
		NodeID: v.NodeID, ThreadID: v.ThreadID, Shared: v.Shared, Error: v.Error,
		LastActiveAt: v.LastActiveAt, ModelActiveAt: v.ModelActiveAt, RecoveryKind: string(v.RecoveryKind),
		CleanupPending: v.CleanupPending, DestroyAt: v.DestroyAt, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt,
		ContainerStatus: string(v.ContainerStatus), Busy: v.Busy, Connected: v.Connected,
		HasCodeServer: v.HasCodeServer, HasACP: v.HasACP, Password: v.Password,
		Endpoints: v.Endpoints, EndpointTransport: v.EndpointTransport,
	}
}

// ErrChatModelUnknown means the sandbox did not report its current chat model.
// AlignChatSettings must not call POST /api/model in that case: that call
// restarts the coding agent. The caller keeps the already applied model for
// this turn and retries on a later one.
var ErrChatModelUnknown = errors.New("chat model unknown")

// ChatSwitch is the outcome of aligning a chat's model settings.
type ChatSwitch struct {
	// Restarted: the settings differed, so the coding agent was restarted.
	Restarted bool
	// Resumed: the restarted agent continues its native conversation and
	// still has the dialogue.
	Resumed bool
}

// PreparedExecution is the resident's applied Agent route.
type PreparedExecution struct {
	Backend          clicatalog.Backend
	ModelID          string
	ConfigurationID  string
	HasConfiguration bool
}

// ErrSandboxLimit rejects admission without changing any existing workload.
type ErrSandboxLimit struct{ Max int }

func (e ErrSandboxLimit) Error() string { return e.Text(lang.Default) }

// Text renders the limit in language l.
func (e ErrSandboxLimit) Text(l lang.Tag) string {
	return prompts.Text(l, prompts.ErrorsSandboxLimit, prompts.Args{"Max": e.Max})
}

func (e ErrSandboxLimit) Is(target error) bool { return target == sandboxapi.ErrCapacity }
