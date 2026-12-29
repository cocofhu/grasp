package session

import (
	"context"
	"errors"
	"slices"

	conversationops "github.com/cocofhu/grasp/plugins/agent-loop/execution"
	grantsapi "github.com/cocofhu/grasp/plugins/agent/api/grants"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
)

var errHandoffTarget = errors.New("handoff target unavailable")

// An existing chat receives an ordinary queued user input. It must not be
// published in the running turn's context or treated as a first messageapi.
func (s *Service) appendHandoff(ctx context.Context, source *conversationapi.Session, id string, turn *conversationTurn, refs []attachments.FileRef) (*conversationapi.Session, error) {
	target, err := s.LoadContext(ctx, id)
	if err != nil || !handoffPeers(source, target, id) {
		return nil, errHandoffTarget
	}
	original, release, err := s.runtime.BeginSubmission(id, turn.ClientMessageID, turn.RequestDigest)
	if err != nil || original != "" {
		turn.ID = original
		return target, err
	}
	defer release()

	origin, ok := turnqueue.HandoffOrigin(ctx)
	if !ok || !s.validHandoffRoute(target) || s.platform == nil {
		return nil, errHandoffTarget
	}
	if review, err := s.runtime.PendingStore().ActionReview(ctx, id); err != nil || review != nil {
		return nil, errors.New("handoff queue unavailable or awaiting review")
	}
	route, err := conversationops.ContentDigest(handoffRoute(target))
	if err != nil {
		return nil, err
	}
	admission := &conversationops.HandoffAdmission{Origin: origin, Artifacts: refs, Route: route}
	if _, err := s.sendConversationTurn(target, turn, nil, admission); err != nil {
		return nil, err
	}
	return target, nil
}

func handoffPeers(source, target *conversationapi.Session, id string) bool {
	return messageapi.IsProjectChat(source.ID) == messageapi.IsProjectChat(target.ID) && source.ID != id && target.ID == id && source.UserID != "" && source.UserID == target.UserID &&
		source.TenantID == target.TenantID && source.ProjectID != "" && source.ProjectID == target.ProjectID &&
		source.SandboxID != 0 && source.SandboxID == target.SandboxID && source.SpaceID != "" && source.SpaceID == target.SpaceID &&
		source.ChatID != "" && target.ChatID != "" && source.ChatID != target.ChatID &&
		!source.WorkspaceDeleted && !target.WorkspaceDeleted && source.ClosedAt == nil && target.ClosedAt == nil &&
		source.Status == sessionstate.Running && target.Status == sessionstate.Running
}

// The owner of a busy FIFO may be a different Server. Recheck the catalog
// there before opening the write transaction or reading any payloads.
func (s *Service) checkForwardedHandoff(id string, h *conversationops.HandoffAdmission) error {
	source, err := s.Load(h.Origin.SessionID)
	if err != nil {
		return errHandoffTarget
	}
	target, err := s.Load(id)
	if err != nil || !handoffPeers(source, target, id) || !s.validHandoffRoute(target) {
		return errHandoffTarget
	}
	a, ok := s.agents.Get(source.AgentName)
	if !ok || !a.Capabilities.HasTool(grantsapi.ToolSendMessage) || len(h.Artifacts) > 0 {
		return turnqueue.ErrPlatformAccess
	}
	return nil
}

// Lock both workspaces before the resident, then both session namespaces in
// the same order as direct sharing. No Gateway calls occur under SQL locks.
func (s *Service) lockHandoff(ctx context.Context, source, target *conversationapi.Session) error {
	spaces := []string{source.SpaceID, target.SpaceID}
	slices.Sort(spaces)
	for _, space := range slices.Compact(spaces) {
		loc, err := s.projects.Resolve(ctx, source.UserID, source.ProjectID, space)
		if err != nil || !loc.Ready || loc.ProjectID != source.ProjectID || loc.SpaceID != space {
			return errHandoffTarget
		}
		if err := s.projects.LockSession(ctx, source.UserID, loc); err != nil {
			return errHandoffTarget
		}
	}
	if err := s.LockWorkspaceAdmission(ctx, source.SandboxID); err != nil {
		return err
	}
	resident, err := projectResident(ctx, s.residentRecords, source.SandboxID, source.ProjectID, source.UserID)
	if err != nil || resident == nil || resident.Status != sandboxstate.SandboxStatusRunning ||
		slices.Contains(resident.PendingChatReleases, source.ChatID) || slices.Contains(resident.PendingChatReleases, target.ChatID) {
		return errHandoffTarget
	}
	first, second := source, target
	if first.ID > second.ID {
		first, second = second, first
	}
	if err := s.LockHandoffSource(ctx, first); err != nil {
		return err
	}
	return s.LockHandoffSource(ctx, second)
}

// commitHandoff participates in PendingStore.save. Its ordinary FIFO receipt
// binds the full input to the target. Reserve the same source key as a new
// chat to prevent concurrent retries from switching destinations or modes.
func (s *Service) commitHandoff(ctx context.Context, id string, b conversationops.AdmissionBinding, q *conversationTurn) error {
	h := b.Handoff
	source, err := s.LoadContext(ctx, h.Origin.SessionID)
	if err != nil || source.ID != h.Origin.SessionID || source.ChatID != h.Origin.ChatID {
		return turnqueue.ErrPlatformAccess
	}
	target, err := s.LoadContext(ctx, id)
	if err != nil || !handoffPeers(source, target, id) || target.ChatID != b.ChatID || target.ChatVersion != b.Version || target.SandboxID != b.SandboxID {
		return errHandoffTarget
	}
	route, err := conversationops.ContentDigest(handoffRoute(target))
	if err != nil || route != h.Route || s.authorize(ctx, source.UserID) != nil {
		return errHandoffTarget
	}
	group, err := s.chatGroup(ctx, source)
	if err != nil || group[0].ID != source.ID || len(h.Artifacts) > 0 {
		return errHandoffTarget
	}
	if err := s.lockHandoff(ctx, source, target); err != nil {
		return err
	}
	subject := turnqueue.PlatformSubject{UserID: source.UserID, ProjectID: source.ProjectID, AgentName: source.AgentName, SandboxID: source.SandboxID, ChatVersion: source.ChatVersion}
	if err := s.platform.CheckHandoff(ctx, h.Origin, subject, len(h.Artifacts) != 0); err != nil {
		return err
	}
	key, err := conversationops.CreationKey(source.UserID, "handoff/"+q.ClientMessageID)
	if err != nil {
		return err
	}
	return s.ReserveCreation(ctx, key, q.RequestDigest)
}
