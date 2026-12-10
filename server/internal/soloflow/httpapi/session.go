package httpapi

import (
	"github.com/cocofhu/grasp/internal/solo"
	soloapi "github.com/cocofhu/grasp/internal/solo/api"
	solosession "github.com/cocofhu/grasp/internal/soloflow/session"
)

// Session projects the current session view for both the workspace and drawer.
func Session(view *solosession.SoloSessionView) *soloapi.SessionView {
	if view == nil {
		return nil
	}
	return &soloapi.SessionView{
		SessionRecord:          solo.PresentSession(&view.SoloSession),
		Busy:                   view.Busy,
		Waiting:                view.Waiting,
		Sandbox:                sandboxView(view.Sandbox),
		ArtifactRunID:          view.ArtifactRunID,
		Capabilities:           view.Capabilities,
		ReasoningEfforts:       view.ReasoningEfforts,
		DefaultReasoningEffort: view.DefaultReasoningEffort,
		ServiceTiers:           view.ServiceTiers,
		Steerable:              view.Steerable,
		IdleReclaimExempt:      view.IdleReclaimExempt,
		Backend:                view.Backend,
		Model:                  view.Model,
		Skills:                 view.Skills,
		BackupSize:             view.BackupSize,
		BackupAt:               view.BackupAt,
	}
}

// Sessions projects the workspace's saved sessions and their runtime summaries.
func Sessions(views []solosession.SoloSessionView) []soloapi.SessionView {
	if views == nil {
		return nil
	}
	out := make([]soloapi.SessionView, len(views))
	for i := range views {
		out[i] = *Session(&views[i])
	}
	return out
}

// MessagePage presents a cursor page with the same saved message shape as the full transcript.
func MessagePage(page solo.MessagePage) soloapi.MessagePage {
	return soloapi.MessagePage{Messages: solo.PresentMessages(page.Messages), HasMore: page.HasMore}
}

func sandboxView(view *solosession.SoloSandboxInfo) *soloapi.SandboxView {
	if view == nil {
		return nil
	}
	return &soloapi.SandboxView{
		ID: view.ID, Name: view.Name, Status: string(view.Status), ContainerStatus: view.ContainerStatus,
		Connected: view.Connected, HasCodeServer: view.HasCodeServer, Paused: view.Paused,
		Error: view.Error, CreatedAt: view.CreatedAt, RecoveryKind: string(view.RecoveryKind),
		ModelActiveAt: view.ModelActiveAt, DestroyAt: view.DestroyAt, ExternalSessions: view.ExternalSessions,
	}
}
