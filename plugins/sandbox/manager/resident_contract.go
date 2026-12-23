package sandboxops

import (
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/prompts"
	sandboxmsg "github.com/cocofhu/grasp/plugins/sandbox/messages"
	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
)

// ResidentView combines a project sandbox record with live observations.
type ResidentView struct {
	sandboxrecord.Resident
	ContainerStatus sandboxstate.SandboxObservationStatus `json:"containerStatus"`
	Busy            bool                                  `json:"busy"`
	Connected       bool                                  `json:"connected"`
	HasCodeServer   bool                                  `json:"hasCodeServer"`
	HasACP          bool                                  `json:"hasAcp"`
}

// PublicView projects the public fields of the sandbox record and its live status.
func (v ResidentView) PublicView() sandboxapi.View {
	return sandboxapi.View{
		KeepAlive: v.KeepAlive,
		ID:        v.ID, ProjectID: v.ProjectID, ProjectOwner: v.ProjectOwner, Name: v.Name, Status: string(v.Status),
		Error:        v.Error,
		LastActiveAt: v.LastActiveAt, ModelActiveAt: v.ModelActiveAt, RecoveryKind: string(v.RecoveryKind),
		CleanupPending: v.CleanupPending, DestroyAt: v.DestroyAt, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt,
		ContainerStatus: string(v.ContainerStatus), Busy: v.Busy, Connected: v.Connected,
		HasCodeServer: v.HasCodeServer, HasACP: v.HasACP,
	}
}

// ErrSandboxLimit rejects admission without changing any existing workload.
type ErrSandboxLimit struct{ Max int }

func (e ErrSandboxLimit) Error() string { return e.Text(lang.Default) }

// Text renders the limit in language l.
func (e ErrSandboxLimit) Text(l lang.Tag) string {
	return prompts.Text(l, sandboxmsg.ErrorsSandboxLimit, prompts.Args{"Max": e.Max})
}

func (e ErrSandboxLimit) Is(target error) bool { return target == sandboxapi.ErrCapacity }
