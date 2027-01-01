package session

import (
	"context"
	"net/http"

	apperr "github.com/cocofhu/grasp/kernel/errors"

	conversationops "github.com/cocofhu/grasp/plugins/agent-loop/execution"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
)

// ArtifactWriteScope uses the caller's transaction for both conversation and
// project access. A shared file or a reference never grants an editing scope.
func (s *Service) ArtifactWriteScope(ctx context.Context, id, actor string) (attachments.Turn, error) {
	if actor == "" {
		origin, ok := turnqueue.HandoffOrigin(ctx)
		if !ok || origin.SessionID != id {
			return attachments.Turn{}, hiddenChat()
		}
		return s.CurrentConversationTurn(ctx, id)
	}
	row, err := s.visibleChat(ctx, id, actor)
	if err != nil {
		return attachments.Turn{}, err
	}
	if row.WorkspaceDeleted {
		return attachments.Turn{}, hiddenChat()
	}
	// visibleChat checks collaborators. Check the owner's project too, since
	// retained history may outlive the project that originally owned it.
	if row.UserID == actor && row.ProjectID != "" {
		p, ok := s.projects.(projectCollaboration)
		if !ok {
			return attachments.Turn{}, conversationErr(http.StatusServiceUnavailable, apperr.APIServiceUnavailable, "project collaboration unavailable")
		}
		owner, err := p.ExecutionOwner(ctx, actor, row.ProjectID)
		if err != nil || owner != row.UserID {
			return attachments.Turn{}, hiddenChat()
		}
	}
	return attachments.Turn{SessionID: row.ID, ChatID: row.ChatID}, nil
}

// ArtifactChanged refreshes subscribers even when no reply is in progress.
// No synthetic delivery or new worker is needed for an editor save.
func (s *Service) ArtifactChanged(id, artifact string, revision int) {
	s.runtime.PendingStore().NotifyPeers(conversationops.ArtifactWakeKey(id))
	if chat := s.lookup(id); chat != nil {
		chat.publish(turnqueue.EventArtifact, map[string]any{"action": "changed", "artifactId": artifact, "artifactRevision": revision})
	}
}
