package httpapi

import (
	"github.com/cocofhu/grasp/internal/services"
	"github.com/cocofhu/grasp/internal/solo"
	soloapi "github.com/cocofhu/grasp/internal/solo/api"
)

// Session projects the current session view for both the workspace and drawer.
func Session(view *services.SoloSessionView) *soloapi.SessionView {
	if view == nil {
		return nil
	}
	return &soloapi.SessionView{
		SessionRecord:          solo.PresentSession(&view.SoloSession),
		Busy:                   view.Busy,
		Waiting:                view.Waiting,
		Sandbox:                view.Sandbox,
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
func Sessions(views []services.SoloSessionView) []soloapi.SessionView {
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
func MessagePage(page services.SoloMessagePage) soloapi.MessagePage {
	return soloapi.MessagePage{Messages: solo.PresentMessages(page.Messages), HasMore: page.HasMore}
}
