package session

import (
	"context"
	"slices"

	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	"github.com/cocofhu/grasp/plugins/agent-loop/execution/handoff"
	grantsapi "github.com/cocofhu/grasp/plugins/agent/api/grants"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
)

// ListHandoffTargets only describes eligible sessions. A later delivery must
// independently authorize the destination at admission.
func (s *Service) ListHandoffTargets(ctx context.Context, call toolapi.Invocation) (string, bool) {
	const denied = "handoff target lookup denied"
	if call.Restricted || s.projects == nil || s.residentRecords == nil {
		return denied, true
	}
	source, err := s.toolSource(ctx, call.SessionID, call.Token, grantsapi.WorkspaceToolTargets)
	if err != nil || source.ID != call.SessionID || source.UserID == "" || source.ProjectID == "" || source.ChatID == "" {
		return denied, true
	}
	resident, err := projectResident(ctx, s.residentRecords, source.SandboxID, source.ProjectID, source.UserID)
	if err != nil || resident == nil || resident.Status != sandboxstate.SandboxStatusRunning {
		return denied, true
	}
	ready := s.handoffSpaces(ctx, source)
	if !ready(source.SpaceID) {
		return denied, true
	}
	available := func(row *conversationapi.Session) bool {
		if row.ChatID == source.ChatID || slices.Contains(resident.PendingChatReleases, row.ChatID) || !ready(row.SpaceID) {
			return false
		}
		return s.validHandoffRoute(row)
	}
	result, err := handoff.ListTargets(ctx, source, call.Arguments, s.HandoffCandidates, available)
	if err != nil {
		return err.Error(), true
	}
	// Discovery can scan more than one batch. A cancellation, restart or
	// revoked grant while scanning must also suppress the response.
	if s.requireTool(ctx, source.ID, call.Token, grantsapi.ToolListHandoffTargets) != nil || ctx.Err() != nil {
		return denied, true
	}
	return result, false
}

func (s *Service) validHandoffRoute(row *conversationapi.Session) bool {
	_, err := s.initialRoute(row.AgentName, handoffRoute(row))
	return err == nil
}

func handoffRoute(row *conversationapi.Session) conversationopsapi.CreateInput {
	return conversationopsapi.CreateInput{
		AgentName: row.AgentName, SpaceID: row.SpaceID,
		InitialConfigurationID: row.CurrentConfigurationID, InitialModelID: row.CurrentModelID,
		ReasoningEffort: row.CurrentReasoningEffort, ServiceTier: row.CurrentServiceTier,
	}
}

// Several chats often share one checkout. Resolve it once per query with
// the original actor, including workspaces other than the source's.
func (s *Service) handoffSpaces(ctx context.Context, source *conversationapi.Session) func(string) bool {
	spaces := make(map[string]bool)
	return func(id string) bool {
		if ready, ok := spaces[id]; ok {
			return ready
		}
		loc, err := s.projects.Resolve(ctx, source.UserID, source.ProjectID, id)
		spaces[id] = err == nil && loc.Ready && loc.ProjectID == source.ProjectID && loc.SpaceID == id
		return spaces[id]
	}
}
