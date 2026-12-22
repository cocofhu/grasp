package httpapi

import (
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	conversation "github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
	sessionapp "github.com/cocofhu/grasp/plugins/agent-loop/execution/session"
)

// Session projects the current session view for both the workspace and drawer.
func Session(view *sessionapp.ConversationView) *conversationapi.SessionView {
	if view == nil {
		return nil
	}
	return &conversationapi.SessionView{
		SessionRecord:          conversation.PresentSession(&view.Session),
		Busy:                   view.Busy,
		Waiting:                view.Waiting,
		Sandbox:                sandboxSummary(view.Sandbox),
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
func Sessions(views []sessionapp.ConversationView) []conversationapi.SessionView {
	if views == nil {
		return nil
	}
	out := make([]conversationapi.SessionView, len(views))
	for i := range views {
		out[i] = *Session(&views[i])
	}
	return out
}

func sandboxSummary(view *sessionapp.ConversationSandboxInfo) *conversationapi.SandboxView {
	if view == nil {
		return nil
	}
	return &conversationapi.SandboxView{
		KeepAlive: view.KeepAlive,
		ID:        view.ID, Name: view.Name, Status: string(view.Status), ContainerStatus: view.ContainerStatus,
		Connected: view.Connected, HasCodeServer: view.HasCodeServer, Paused: view.Paused,
		Error: view.Error, CreatedAt: view.CreatedAt, RecoveryKind: string(view.RecoveryKind),
		ModelActiveAt: view.ModelActiveAt, DestroyAt: view.DestroyAt, ExternalSessions: view.ExternalSessions,
	}
}
