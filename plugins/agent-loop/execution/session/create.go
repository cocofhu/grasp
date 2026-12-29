package session

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	conversationops "github.com/cocofhu/grasp/plugins/agent-loop/execution"
	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	"github.com/cocofhu/grasp/plugins/agent-loop/execution/handoff"
	"github.com/cocofhu/grasp/plugins/agent-loop/execution/selection"
	"github.com/cocofhu/grasp/plugins/agent/api/agenterr"
	agentcodes "github.com/cocofhu/grasp/plugins/agent/api/errcodes"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	projectscodes "github.com/cocofhu/grasp/plugins/projects/api/errcodes"
	projectapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api"
	workspaceapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/workspace"
	sandboxops "github.com/cocofhu/grasp/plugins/sandbox/manager"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
)

func conversationTitle(in conversationopsapi.CreateInput, agent string) string {
	if t := strings.TrimSpace(in.Title); t != "" {
		return truncRunes(t, 60)
	}
	return agent + " · " + time.Now().Format("01-02 15:04")
}

func truncRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

func (s *Service) resolveSessionLocation(ctx context.Context, user string, in conversationopsapi.CreateInput) (projectapi.Location, error) {
	loc, err := s.projects.Resolve(ctx, user, in.ProjectID, in.SpaceID)
	if err != nil {
		return projectapi.Location{}, err
	}
	if !loc.Ready {
		return projectapi.Location{}, conversationErr(http.StatusConflict, apperr.RequestConflict, "workspace is not ready")
	}
	if in.SourceSessionID != "" {
		source, err := s.requireWritable(in.SourceSessionID, user)
		if err != nil {
			return projectapi.Location{}, err
		}
		if source.ProjectID != loc.ProjectID {
			return projectapi.Location{}, conversationErr(http.StatusConflict, apperr.RequestConflict, "source belongs to another project")
		}
	}
	return loc, nil
}

// Creation is idempotent even when the response is lost before the first
// message is sent. The key is scoped to the authenticated account.
func (s *Service) Create(ctx context.Context, user string, in conversationopsapi.CreateInput) (*ConversationView, error) {
	if in.ParentSessionID != "" {
		in.SourceSessionID = in.ParentSessionID
	}
	digest, err := conversationops.ContentDigest(in)
	if err != nil {
		return nil, err
	}
	row, err := s.reserveSession(ctx, user, in, digest, nil)
	if err != nil {
		return nil, err
	}
	return s.Get(ctx, row.ID, user)
}

// reserveSession binds the complete request digest to the new session.
// For a handoff the first turn is part of the same database transaction.
func (s *Service) reserveSession(ctx context.Context, user string, in conversationopsapi.CreateInput, digest string, first *handoff.Task) (*conversationapi.Session, error) {
	if s.sbx == nil || s.agents == nil || s.projects == nil || s.env == nil {
		return nil, errors.New("project service unavailable")
	}
	key, err := conversationops.CreationKey(user, in.RequestID)
	if err != nil {
		return nil, err
	}
	if in.RequestID != "" {
		existing, err := s.existingSession(ctx, key, user, in.SourceSessionID, digest)
		if existing != nil || err != nil {
			return existing, err
		}
	}
	loc, err := s.resolveSessionLocation(ctx, user, in)
	if err != nil {
		return nil, err
	}
	row, err := s.openingSession(user, in)
	if err != nil {
		return nil, err
	}
	if err := s.setChatScope(ctx, row, loc, in.SourceSessionID); err != nil {
		return nil, err
	}
	if in.ExpectedShared != nil && *in.ExpectedShared != messageapi.IsProjectChat(row.ID) {
		return nil, projectapi.ErrSharingChanged
	}
	if first == nil {
		loc, err = s.manualWorkspace(ctx, user, in, loc, key, digest)
		if err != nil {
			return nil, err
		}
	}
	row.Repos = loc.SpaceRepos
	row.TaskID, row.WorkspaceKind = loc.TaskID, loc.WorkspaceKind
	row.CreateDigest = digest
	row.ProjectID, row.SpaceID, row.SourceSessionID, row.WorkDir = loc.ProjectID, loc.SpaceID, in.SourceSessionID, loc.Dir
	row.ChatID = uuid.NewString()
	if err := s.bindProjectSandbox(ctx, loc, row); err != nil {
		return nil, err
	}
	if first == nil {
		err = s.publishManualSession(ctx, user, loc, key, in.ParentSessionID, row)
	} else {
		err = (handoff.Executor{Records: s, Share: s.shareHandoff}).Publish(ctx, loc, key, row, first, s.runtime, s.publishSession)
	}
	if err != nil {
		if in.RequestID != "" {
			existing, lookupErr := s.existingSession(ctx, key, user, in.SourceSessionID, digest)
			if existing != nil || lookupErr != nil {
				return existing, lookupErr
			}
		}
		return nil, err
	}
	if s.repositories != nil {
		for _, repo := range loc.SpaceRepos {
			s.repositories.Touch(repo.RepositoryID)
		}
	}
	// A very fast launch can finish between reservation and insertion.
	if row.Status == sessionstate.Starting {
		s.syncStartup(row)
	}
	return row, nil
}

func (s *Service) bindProjectSandbox(ctx context.Context, loc projectapi.Location, row *conversationapi.Session) error {
	sb, err := s.env.ProjectSandbox(ctx, loc.ProjectOwner, loc.ProjectID, loc.Repos)
	if err != nil {
		var lim sandboxops.ErrSandboxLimit
		if errors.As(err, &lim) {
			return sandboxLimit(lim)
		}
		return err
	}
	row.SandboxID = sb.ID
	if !starting(sb.Status) {
		row.Status = sessionstate.Running
	}
	return nil
}

// Recheck the sharing policy in the same transaction that publishes a new top-level chat.
func (s *Service) publishManualSession(ctx context.Context, user string, loc projectapi.Location, key, parentID string, row *conversationapi.Session) error {
	return s.publishSession(ctx, user, loc, func(txCtx context.Context) error {
		if row.SourceSessionID == "" {
			if err := s.checkChatScope(txCtx, row); err != nil {
				return err
			}
		}
		return s.createEmptySession(txCtx, key, parentID, row)
	})
}

// Validate the group while holding the workspace and parent records in
// the same transaction as insertion. A manual creation has no turn token.
func (s *Service) createEmptySession(ctx context.Context, key, parentID string, row *conversationapi.Session) error {
	if parentID == "" {
		return s.CreateSessionWithKey(ctx, key, row)
	}
	parent, err := s.LoadContext(ctx, parentID)
	if err != nil || parent.UserID != row.UserID || messageapi.IsProjectChat(parent.ID) != messageapi.IsProjectChat(row.ID) || parent.ProjectID != row.ProjectID || parent.SpaceID != row.SpaceID || parent.SandboxID != row.SandboxID {
		return errHandoffTarget
	}
	if err := s.LockHandoffSource(ctx, parent); err != nil {
		return err
	}
	group, err := s.chatGroup(ctx, parent)
	if err != nil || group[0].ID != parent.ID {
		return errHandoffTarget
	}
	if err := turnqueue.CheckPlatformCall(ctx, parent.ID, ""); err != nil {
		return err
	}
	return s.CreateSessionWithKey(ctx, key, row)
}

// A user can start a side chat in a copy only through an existing conversation.
// Unlike a handoff, this does not transfer a task, messages or tool permissions.
func (s *Service) sideWorkspace(user string, in conversationopsapi.CreateInput, loc projectapi.Location) (projectapi.Location, error) {
	if len(in.WorkspaceMode) != 0 && in.WorkspaceMode != workspaceapi.WorkspaceInherit {
		return projectapi.Location{}, conversationErr(http.StatusBadRequest, apperr.InvalidRequestBody, "side chat must share its parent's workspace")
	}
	parent, err := s.requireWritable(in.ParentSessionID, user)
	if err != nil {
		return projectapi.Location{}, err
	}
	if parent.ProjectID != loc.ProjectID || parent.SpaceID != loc.SpaceID || parent.Status != sessionstate.Running {
		return projectapi.Location{}, conversationErr(http.StatusConflict, apperr.RequestConflict, "parent is not running in this workspace")
	}
	return loc, nil
}

// Handoffs resolve their source or reserve their own copy before reaching this point.
func (s *Service) manualWorkspace(ctx context.Context, user string, in conversationopsapi.CreateInput, loc projectapi.Location, key, digest string) (projectapi.Location, error) {
	if in.ParentSessionID != "" {
		return s.sideWorkspace(user, in, loc)
	}
	if loc.WorkspaceKind == workspaceapi.WorkspaceIsolated {
		return projectapi.Location{}, conversationErr(http.StatusBadRequest, apperr.InvalidRequestBody, "choose a task default workspace")
	}
	reservationID := uuid.NewSHA1(uuid.NameSpaceURL, []byte("session/"+key)).String()
	if len(in.WorkspaceMode) == 0 || in.WorkspaceMode == workspaceapi.WorkspaceInherit {
		return loc, nil
	}
	if in.WorkspaceMode != workspaceapi.WorkspaceIsolate {
		return projectapi.Location{}, conversationErr(http.StatusBadRequest, apperr.InvalidRequestBody, "unknown workspace mode")
	}
	if in.RequestID == "" {
		return projectapi.Location{}, conversationErr(http.StatusBadRequest, apperr.InvalidRequestBody, "workspace copy requires a request ID")
	}
	// Display titles may contain a timestamp. A retry must reproduce the
	// exact reservation, even across a server restart.
	name := strings.TrimSpace(in.Title)
	if name == "" {
		name = strings.TrimSpace(in.AgentName)
	}
	space, err := s.projects.CreateSpace(ctx, user, loc.ProjectID, projectapi.SpaceInput{
		ExpectedShared: in.ExpectedShared,
		RequestID:      reservationID,
		ReserveSession: func(tx context.Context) error { return s.ReserveCreation(tx, key, digest) },
		Name:           truncRunes(name, 60), Isolated: true, SourceSpaceID: loc.SpaceID, HandoffDigest: digest,
	})
	if err != nil {
		return projectapi.Location{}, err
	}
	if !space.Ready {
		if path := space.NestedRepositoryPath(); path != "" {
			return projectapi.Location{}, conversationErrParams(http.StatusConflict, projectscodes.WorkspaceNestedRepository,
				"cannot snapshot nested Git repository %q", map[string]any{"path": path}, path)
		}
		return projectapi.Location{}, conversationErr(http.StatusConflict, apperr.RequestConflict, "snapshot unavailable")
	}
	in.SpaceID = space.ID
	return s.resolveSessionLocation(ctx, user, in)
}

func starting(status sandboxstate.SandboxStatus) bool {
	return status == sandboxstate.SandboxStatusCreating || status == sandboxstate.SandboxStatusPulling
}

func (s *Service) syncStartup(row *conversationapi.Session) {
	if sb, err := s.sbx.Get(row.SandboxID); err == nil {
		s.applyStartup(row, sb)
	}
}

// Validate an isolated target before its checkout reserves any durable state.
// Opening the receiving session validates the route again after checkout.
func (s *Service) validateHandoffTarget(name string) error {
	_, err := s.initialRoute(name, conversationopsapi.CreateInput{})
	return err
}

func (s *Service) initialRoute(agentName string, in conversationopsapi.CreateInput) (selection.Route, error) {
	agent, ok := s.agents.Get(agentName)
	if !ok {
		return selection.Route{}, agenterr.NewAgentNotFound(agentName)
	}
	if strings.TrimSpace(string(s.sbx.EffectiveAgent(agent).AcpBackend)) == "" {
		return selection.Route{}, conversationErrParams(http.StatusBadRequest, agentcodes.AgentNoBackend, "agent %q has no coding CLI configured",
			map[string]any{"agent": agentName}, agentName)
	}
	return s.selection.Initial(agent, selection.Route{
		ConfigurationID: in.InitialConfigurationID, ModelID: in.InitialModelID,
		ReasoningEffort: in.ReasoningEffort, ServiceTier: in.ServiceTier,
	})
}

func (s *Service) openingSession(user string, in conversationopsapi.CreateInput) (*conversationapi.Session, error) {
	agentName := strings.TrimSpace(in.AgentName)
	route, err := s.initialRoute(agentName, in)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	return &conversationapi.Session{
		ID: messageapi.IDPrefix + uuid.NewString(), UserID: user, Title: conversationTitle(in, agentName), AgentName: agentName,
		AutoTitle:      strings.TrimSpace(in.Title) == "",
		InitialModelID: route.ModelID, Status: sessionstate.Starting, LastActiveAt: &now,
		InitialConfigurationID: route.ConfigurationID, CurrentConfigurationID: route.ConfigurationID, AppliedConfigurationID: route.ConfigurationID,
		CurrentModelID: route.ModelID, AppliedModelID: route.ModelID,
		CurrentReasoningEffort: route.ReasoningEffort, AppliedReasoningEffort: route.ReasoningEffort,
		CurrentServiceTier: route.ServiceTier, AppliedServiceTier: route.ServiceTier,
	}, nil
}

func (s *Service) existingSession(ctx context.Context, key, user, source, digest string) (*conversationapi.Session, error) {
	id, err := s.CreationSessionID(ctx, key, digest)
	if err != nil || id == "" {
		return nil, err
	}
	prev, err := s.Require(id, user)
	if err != nil {
		return nil, err
	}
	if prev.CreateDigest != digest || prev.SourceSessionID != source {
		return nil, conversationErr(http.StatusConflict, apperr.RequestConflict, "creation id already used")
	}
	return prev, nil
}
