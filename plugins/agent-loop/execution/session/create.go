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

func conversationTitle(in conversationopsapi.CreateInput, agent string) (string, sessionstate.TitleState) {
	if t := strings.TrimSpace(in.Title); t != "" {
		return truncRunes(t, 60), sessionstate.TitleFixed
	}
	return agent + " · " + time.Now().Format("01-02 15:04"), sessionstate.TitlePending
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
	row, err := s.reserveSession(ctx, user, in, digest)
	if err != nil {
		return nil, err
	}
	return s.Get(ctx, row.ID, user)
}

// reserveSession binds the complete request digest to the new session.
func (s *Service) reserveSession(ctx context.Context, user string, in conversationopsapi.CreateInput, digest string) (*conversationapi.Session, error) {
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
	loc, err = s.manualWorkspace(ctx, user, in, loc, key, digest)
	if err != nil {
		return nil, err
	}
	row.CreateDigest, row.SourceSessionID = digest, in.SourceSessionID
	// Claim the task's initial directory atomically with the first chat.
	// Later chats check out separately, outside the database transaction.
	claim := in.ParentSessionID == "" && len(in.WorkspaceMode) == 0 && loc.Dir != "." && loc.SpaceID == in.SpaceID
	publish := func(claim bool) error {
		if err := s.bindProjectSandbox(ctx, loc, row); err != nil {
			return err
		}
		return s.publishManualSession(ctx, user, loc, key, in.ParentSessionID, row, claim)
	}
	err = publish(claim)
	if errors.Is(err, errWorkspaceOccupied) {
		loc, err = s.checkoutChat(ctx, user, in, loc, key, digest, false)
		if err == nil {
			err = publish(false)
		}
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
	row.Repos = loc.SpaceRepos
	row.TaskID, row.WorkspaceKind = loc.TaskID, loc.WorkspaceKind
	row.ProjectID, row.SpaceID, row.WorkDir = loc.ProjectID, loc.SpaceID, loc.Dir
	row.ChatID = uuid.NewString()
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

var errWorkspaceOccupied = errors.New("task workspace already has a chat")

// Recheck the sharing policy in the same transaction that publishes a new top-level chat.
func (s *Service) publishManualSession(ctx context.Context, user string, loc projectapi.Location, key, parentID string, row *conversationapi.Session, claim bool) error {
	return s.publishSession(ctx, user, loc, func(txCtx context.Context) error {
		if row.SourceSessionID == "" {
			if err := s.checkChatScope(txCtx, row); err != nil {
				return err
			}
		}
		if claim {
			occupied, err := s.WorkspaceOccupied(txCtx, loc.ProjectID, loc.SpaceID)
			if err != nil {
				return err
			}
			if occupied {
				return errWorkspaceOccupied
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

// A user can start a side chat in a linked worktree only through an existing conversation.
// The side chat starts empty and gets its own turn grants.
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

// Only a user opening a new main chat can request a separate worktree.
func (s *Service) manualWorkspace(ctx context.Context, user string, in conversationopsapi.CreateInput, loc projectapi.Location, key, digest string) (projectapi.Location, error) {
	if in.ParentSessionID != "" {
		return s.sideWorkspace(user, in, loc)
	}
	if loc.WorkspaceKind == workspaceapi.WorkspaceIsolated {
		return projectapi.Location{}, conversationErr(http.StatusBadRequest, apperr.InvalidRequestBody, "choose a task default workspace")
	}
	// A direct API call may supply the project baseline or omit spaceId.
	// Never bind a new coding chat to the shared Source checkout.
	baseline := loc.Dir == "." && len(loc.SpaceRepos) != 0
	switch {
	case len(in.WorkspaceMode) == 0 || in.WorkspaceMode == workspaceapi.WorkspaceInherit:
		if !baseline {
			return loc, nil
		}
	case in.WorkspaceMode == workspaceapi.WorkspaceIsolate:
		if key == "" {
			return projectapi.Location{}, conversationErr(http.StatusBadRequest, apperr.InvalidRequestBody, "chat workspace requires a request ID")
		}
	default:
		return projectapi.Location{}, conversationErr(http.StatusBadRequest, apperr.InvalidRequestBody, "unknown workspace mode")
	}
	return s.checkoutChat(ctx, user, in, loc, key, digest, baseline)
}

func (s *Service) checkoutChat(ctx context.Context, user string, in conversationopsapi.CreateInput, loc projectapi.Location, key, digest string, baseline bool) (projectapi.Location, error) {
	// Repeated requests must use the same reservation, even across restarts.
	input := projectapi.SpaceInput{ExpectedShared: in.ExpectedShared, HandoffDigest: digest}
	if key != "" {
		input.RequestID = uuid.NewSHA1(uuid.NameSpaceURL, []byte("session/"+key)).String()
		input.ReserveSession = func(tx context.Context) error { return s.ReserveCreation(tx, key, digest) }
	} else {
		input.RequestID = uuid.NewString()
	}
	if baseline {
		input.Name = "chat-" + input.RequestID[:8]
	} else {
		input.Isolated, input.SourceSpaceID = true, loc.SpaceID
		name := strings.TrimSpace(in.Title)
		if name == "" {
			name = strings.TrimSpace(in.AgentName)
		}
		input.Name = truncRunes(name, 60)
	}
	space, err := s.projects.CreateSpace(ctx, user, loc.ProjectID, input)
	if err != nil {
		return projectapi.Location{}, err
	}
	if !space.Ready {
		for _, repo := range space.Repos {
			switch repo.Error {
			case projectapi.SourceChanged:
				return projectapi.Location{}, apperr.New(http.StatusConflict, projectscodes.WorkspaceSourceChanged, "source is not safe to update", map[string]any{"repo": repo.Name})
			case projectapi.SourceFetchFailed:
				return projectapi.Location{}, apperr.New(http.StatusServiceUnavailable, projectscodes.WorkspaceSourceFetchFailed, "failed to fetch upstream", map[string]any{"repo": repo.Name})
			}
		}
		return projectapi.Location{}, conversationErr(http.StatusServiceUnavailable, projectscodes.WorkspaceUnavailable, "chat workspace checkout failed")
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

func (s *Service) initialRoute(agentName string, in conversationopsapi.CreateInput) (selection.Route, error) {
	agent, ok := s.agents.Get(agentName)
	if !ok {
		return selection.Route{}, agenterr.NewAgentNotFound(agentName)
	}
	if strings.TrimSpace(string(agent.AcpBackend)) == "" {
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
	title, state := conversationTitle(in, agentName)
	return &conversationapi.Session{
		ID: messageapi.IDPrefix + uuid.NewString(), UserID: user, Title: title, TitleState: state, AgentName: agentName,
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
