package session

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/acpchunk"
	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"
	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/blob"
	"github.com/cocofhu/grasp/internal/chatsession"
	"github.com/cocofhu/grasp/internal/clicatalog"
	hostingapi "github.com/cocofhu/grasp/internal/codehosting/api"
	conversationapi "github.com/cocofhu/grasp/internal/conversation/api"
	"github.com/cocofhu/grasp/internal/conversation/api/workspaceowner"
	"github.com/cocofhu/grasp/internal/conversationops"
	"github.com/cocofhu/grasp/internal/lang"
	modelapi "github.com/cocofhu/grasp/internal/modelconfig/api"
	modelcatalog "github.com/cocofhu/grasp/internal/modelconfig/api/catalog"
	"github.com/cocofhu/grasp/internal/modelconfig/api/modelrouting"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/modelselection"
	projectapi "github.com/cocofhu/grasp/internal/projects/api"
	refapi "github.com/cocofhu/grasp/internal/reference/api"
	repositoryapi "github.com/cocofhu/grasp/internal/repositories/api"
	"github.com/cocofhu/grasp/internal/repositories/api/reporef"
	sandboxrecord "github.com/cocofhu/grasp/internal/sandbox/api/record"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/sandboxops"
)

const (
	// conversationPrepareTimeout bounds waiting for a cold sandbox (image pull + clone).
	conversationPrepareTimeout = 20 * time.Minute
	conversationWakeAttempts   = 3
)

// conversationWakeRetryDelay separates wake attempts of one turn; tests shrink it.
var conversationWakeRetryDelay = 3 * time.Second

// ConversationCreateInput reserves an empty conversation. Sending is a separate action.
type ConversationCreateInput struct {
	ProjectID              string `json:"projectId"`
	SpaceID                string `json:"spaceId"`
	SourceSessionID        string `json:"-"`
	RequestID              string `json:"requestId"`
	AgentName              string `json:"agentName"`
	Title                  string `json:"title"`
	InitialModelID         string `json:"initialModelId,omitempty"`
	InitialConfigurationID string `json:"initialConfigurationId,omitempty"`
	ReasoningEffort        string `json:"reasoningEffort,omitempty"`
	ServiceTier            string `json:"serviceTier,omitempty"`
}

// ConversationSandboxInfo is the sandbox state shown on a session.
type ConversationSandboxInfo struct {
	KeepAlive       bool                 `json:"keepAlive"`
	ID              uint                 `json:"id"`
	Name            string               `json:"name"`
	Status          models.SandboxStatus `json:"status"`
	ContainerStatus string               `json:"containerStatus,omitempty"`
	Connected       bool                 `json:"connected"`
	HasCodeServer   bool                 `json:"hasCodeServer"`
	// Paused is set on live views of a running session whose provider
	// sandbox is exited/stopped without a user stop.
	Paused    bool   `json:"paused,omitempty"`
	Error     string `json:"error,omitempty"`
	CreatedAt string `json:"createdAt,omitempty"`
	// RecoveryKind is "snapshot" (E2B, idle-reclaimed) or "files" (Docker/K8s).
	RecoveryKind models.SandboxRecoveryKind `json:"recoveryKind,omitempty"`
	// ModelActiveAt starts the idle interval; IDE and terminal traffic do not move it.
	ModelActiveAt *time.Time `json:"modelActiveAt,omitempty"`
	// DestroyAt is when idle reclaim saves and pauses the sandbox (live views only).
	DestroyAt *time.Time `json:"destroyAt,omitempty"`
	// ExternalSessions counts open local IDE connections through the SSH gateway.
	ExternalSessions int `json:"externalSessions,omitempty"`
}

// ConversationView is the API shape of a session.
type ConversationView struct {
	conversationapi.Session
	Busy             bool                      `json:"busy"`
	Waiting          int                       `json:"waiting"`
	Sandbox          *ConversationSandboxInfo  `json:"sandbox,omitempty"`
	Capabilities     *models.AgentCapabilities `json:"capabilities,omitempty"`
	ReasoningEfforts []string                  `json:"reasoningEfforts"`
	// DefaultReasoningEffort is the listed level the tool itself runs the
	// model at, when its catalog names one.
	DefaultReasoningEffort string   `json:"defaultReasoningEffort,omitempty"`
	ServiceTiers           []string `json:"serviceTiers"`
	Steerable              bool     `json:"steerable,omitempty"`
	// IdleReclaimExempt is nil until the gateway's reclaim support is known.
	IdleReclaimExempt *bool `json:"idleReclaimExempt,omitempty"`
	// Backend and Model describe the Agent CLI for display.
	Backend    clicatalog.Backend `json:"backend,omitempty"`
	Model      string             `json:"model,omitempty"`
	Skills     []string           `json:"skills,omitempty"`
	BackupSize int64              `json:"backupSize,omitempty"`
	BackupAt   *time.Time         `json:"backupAt,omitempty"`
}

type conversationChatter interface {
	ChatWithTimeout(ctx context.Context, id uint, text string, images []models.PromptImage, timeout time.Duration, execution *models.ChatExecution, onEvent func(json.RawMessage)) (*models.TokenUsage, models.TokenUsageByModel, error)
	Cancel(id uint)
}

type conversationAgentCatalog interface {
	Get(name string) (agentapi.Agent, bool)
	Effective(agentapi.Agent) agentapi.Agent
}

// ConversationService runs one Agent and a FIFO of turns per session. A project
// shares its sandbox across workspaces, each with its own repository selection.
type ConversationService struct {
	projects projectapi.Service
	env      sandboxops.ProjectRuntime
	conversationRows
	blobs blob.Store

	sbx          ConversationResidents
	agents       conversationAgentCatalog
	repositories repositoryapi.Repositories
	chat         conversationChatter
	runtime      *conversationops.Runtime[conversationChat]
	releasing    sync.Map // concurrent user and recovery attempts, keyed by session ID

	// mu guards the chat registry, github and pausedSandboxes.
	mu     sync.Mutex
	github hostingapi.GitHubReferences
	// pausedSandboxes dedupes paused status pushes until the resident recovers.
	pausedSandboxes  map[uint]bool
	referenceSources refapi.Module
}

type conversationChat struct {
	svc      *ConversationService
	id       string
	sess     *chatsession.Session[*conversationTurn]
	stream   *chatsession.Stream
	streamID string
	// Serialize reading and publishing saved settings so concurrent viewers
	// cannot receive an older selection after a newer one.
	settingsMu sync.Mutex

	// mu guards the running turn's live state below: reset when a turn
	// begins, filled by execute and onAcp, cleared by the turn-end publish,
	// and read by Subscribe and the preview readers.
	mu        sync.Mutex
	phase     ConversationPhase
	sandboxID uint
	turnID    string
	reply     sandbox.Reply
	events    acpchunk.EventLog
	execution *models.ChatExecution
}

type conversationTurn = conversationops.Turn

// NewConversationService builds the service. sbx may be nil in tests that only touch
// persistence.
func NewConversationService(db *gorm.DB, sbx ConversationResidents, agents conversationAgentCatalog, repositories repositoryapi.Repositories) *ConversationService {
	s := &ConversationService{
		conversationRows: newConversationRows(db), sbx: sbx, agents: agents, repositories: repositories,
		pausedSandboxes: map[uint]bool{},
	}
	s.runtime = s.newConversationRuntime()
	if sbx != nil {

		sbx.SetConversationSandboxDestroyHook(s.onSandboxGone)
		sbx.SetConversationSandboxRecoveredHook(s.onSandboxRecovered)
		sbx.SetConversationSandboxPausedHook(s.onSandboxPaused)
		sbx.SetConversationBusyLookup(func(id uint) bool {
			for _, sessionID := range s.SessionsUsingSandbox(id) {
				if c := s.lookup(sessionID); c != nil {
					snapshot := c.sess.Snapshot()
					if snapshot.Busy || snapshot.Waiting > 0 {
						return true
					}
				}
				if s.runtime.Deferred(sessionID) {
					return true
				}
			}
			return false
		})
	}
	return s
}

// SetBlobStore wires attachment externalization for Conversation turns.
func (s *ConversationService) SetBlobStore(store blob.Store) { s.blobs = store }

// SetChatterForTest replaces the sandbox chat backend.
func (s *ConversationService) SetChatterForTest(c conversationChatter) { s.chat = c }

func (s *ConversationService) Repositories() repositoryapi.Repositories { return s.repositories }

// ActiveRepositorySessionCount counts active Conversations with this repository.
func (s *ConversationService) ActiveRepositorySessionCount(id string) int {
	active, _ := workspaceowner.ActiveRepositorySessions(s.db, id)
	return len(active)
}

// sessionSandboxRunning verifies the project binding before allowing live access.
// A session keeps its stored artifacts even when its guest has been removed.
func (s *ConversationService) sessionSandboxRunning(row *conversationapi.Session) (bool, error) {
	if row.SandboxID == 0 {
		return false, nil
	}
	resident, err := s.residentRecords.Get(row.SandboxID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !resident.OwnedBy(row.UserID) || *resident.ProjectID != row.ProjectID {
		return false, conversationErr(http.StatusNotFound, apperr.SessionNotFound, "session resource unavailable")
	}
	return !resident.CleanupPending && resident.Status == models.SandboxStatusRunning, nil
}

// acceptInitialModel checks a Conversation start selection against the Agent's current
// model configuration. Empty means the primary model. The configuration itself
// is never updated.
func (s *ConversationService) acceptInitialModel(agent agentapi.Agent, requested string) (string, error) {
	requested = strings.TrimSpace(requested)
	if requested == "" {
		return "", nil
	}
	if agent.ModelBinding == nil || agent.ModelBinding.Kind != modelrouting.BindingConfiguration || strings.TrimSpace(agent.ModelBinding.ConfigurationID) == "" {
		return "", modelNotInConfiguration()
	}
	configuration, err := modelcatalog.NewConfigurations(s.db).Get(agent.ModelBinding.ConfigurationID)
	if err != nil || configuration.State != modelrouting.RoutingActive || configuration.Backend != clicatalog.Backend(strings.TrimSpace(string(agent.AcpBackend))) {
		return "", modelNotInConfiguration()
	}
	if !modelrouting.AcceptsConfiguredModel(configuration.Binding, requested) {
		return "", modelNotInConfiguration()
	}
	if configuration.Binding.Kind == modelrouting.BindingConnection {
		connection, connErr := modelcatalog.NewConnections(s.db).Get(configuration.Binding.ConnectionID)
		if connErr != nil || !modelrouting.ModelInCatalog(connection, requested) {
			return "", modelUnavailable()
		}
	}
	if requested == strings.TrimSpace(configuration.Binding.ModelID) {
		return "", nil
	}
	return requested, nil
}

func (s *ConversationService) agentMeta(name string) (backend clicatalog.Backend, model string) {
	if s.agents == nil {
		return clicatalog.BackendUnset, ""
	}
	a, ok := s.agents.Get(name)
	if !ok {
		return clicatalog.BackendUnset, ""
	}
	if s.sbx != nil {
		a = s.sbx.EffectiveAgent(a)
	}
	return a.AcpBackend, strings.TrimSpace(a.Env["ACP_BRIDGE_MODEL"])
}

func (s *ConversationService) populateAgentView(ctx context.Context, v *ConversationView, live bool) {
	row := &v.Session
	v.Backend, v.Model = s.agentMeta(row.AgentName)
	if s.agents == nil {
		return
	}
	agent, ok := s.agents.Get(row.AgentName)
	if !ok {
		return
	}
	if agent.Capabilities != nil {
		v.Capabilities = agent.Capabilities.Clone()
	}
	if s.sbx != nil {
		agent = s.sbx.EffectiveAgent(agent)
	}
	v.Skills = conversationSkills(agent.Files)

	selected, err := s.sessionAgent(row)
	if err != nil {
		v.Backend, v.Model = clicatalog.BackendUnset, ""
		return
	}
	v.Backend = selected.AcpBackend
	if cfg, err := modelcatalog.NewConfigurations(s.db).Get(selected.ModelBinding.ConfigurationID); err == nil {
		v.Model = cfg.Binding.ModelID
	}
	model := chatModelID(row)
	if choices := s.reasoningEfforts(selected, model); choices != nil {
		v.ReasoningEfforts = choices
	}
	if live {
		if choices := s.liveReasoningEfforts(ctx, row, selected, model); choices != nil {
			v.ReasoningEfforts = choices
		}
	}
	if def := s.toolDefaultEffort(selected, model); slices.Contains(v.ReasoningEfforts, def) {
		v.DefaultReasoningEffort = def
	}
}

// conversationLiveViewBudget bounds every guest probe behind one session detail read.
// A busy or unreachable sandbox must not hold the saved session and history
// hostage: once it is spent the view keeps the persisted values and reports
// the container status as unknown.
var conversationLiveViewBudget = 3 * time.Second

func (s *ConversationService) view(ctx context.Context, row *conversationapi.Session, live bool) ConversationView {
	if live {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, conversationLiveViewBudget)
		defer cancel()
	}
	v := ConversationView{Session: *row, ReasoningEfforts: []string{}, ServiceTiers: s.ServiceTiers(row)}
	v.AgentLanguage = string(row.Language())
	s.populateAgentView(ctx, &v, live)
	if c := s.lookup(row.ID); c != nil {
		sn := c.sess.Snapshot()
		v.Busy, v.Waiting = sn.Busy, sn.Waiting
	}
	if s.sbx == nil || row.WorkspaceDeleted {
		return v
	}
	v.WorkDir = path.Join(s.sbx.WorkspaceDir(), row.WorkDir)
	var sb *sandboxrecord.Resident
	if row.SandboxID != 0 {
		v.Steerable = s.steerable(row.ID)
		var err error
		sb, err = s.sbx.Get(row.SandboxID)
		if err != nil {
			return v
		}
	}
	kind := s.sbx.RecoveryKindForView(sb)
	if kind != models.SandboxRecoveryKindUnset {
		exempt := kind == models.SandboxRecoveryKindFiles
		v.IdleReclaimExempt = &exempt
	}
	if sb == nil {
		return v
	}
	if point, ok := sb.LatestRecoveryPoint(); ok {
		v.BackupSize, v.BackupAt = point.Size, &point.CreatedAt
	}
	info := &ConversationSandboxInfo{
		KeepAlive: sb.KeepAlive,
		ID:        sb.ID, Name: sb.Name, Status: sb.Status, Error: sb.Error,
		HasCodeServer: sb.CodeServerPort > 0, CreatedAt: sb.CreatedAt.Format(time.RFC3339),
		RecoveryKind: kind, ModelActiveAt: sb.ModelActiveAt, ExternalSessions: s.sbx.ExternalSessions(sb.ID),
	}
	if live {
		if gv, err := s.sbx.GetView(ctx, sb.ID); err == nil && gv != nil {
			info.Status = gv.Status
			info.ContainerStatus = string(gv.ContainerStatus)
			info.Connected = gv.Connected
			info.HasCodeServer = gv.HasCodeServer
			info.DestroyAt = gv.DestroyAt
			info.Paused = row.Status == models.ConversationStatusRunning &&
				(gv.ContainerStatus == models.SandboxObservationExited || gv.ContainerStatus == models.SandboxObservationStopped)
		}
	}
	v.Sandbox = info
	return v
}

// List returns the user's sessions, newest activity first. status filters
// to "active" (starting/running) when set.
func (s *ConversationService) List(ctx context.Context, user, status string) ([]ConversationView, error) {
	rows, err := s.ListOwned(user, status == ConversationListFilterActive)
	if err != nil {
		return nil, err
	}
	out := make([]ConversationView, 0, len(rows))
	for i := range rows {
		out = append(out, s.view(ctx, &rows[i], false))
	}
	return out, nil
}

// Get returns one session with live sandbox state, bounded by
// conversationLiveViewBudget.
func (s *ConversationService) Get(ctx context.Context, id, user string) (*ConversationView, error) {
	row, err := s.Require(id, user)
	if err != nil {
		return nil, err
	}
	v := s.view(ctx, row, true)
	return &v, nil
}

func conversationTitle(in ConversationCreateInput, agent string) string {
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

func (s *ConversationService) SetProjects(projects projectapi.Service, env sandboxops.ProjectRuntime) {
	s.projects, s.env = projects, env
}

func (s *ConversationService) resolveSessionLocation(ctx context.Context, user string, in ConversationCreateInput) (projectapi.Location, error) {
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
func (s *ConversationService) Create(ctx context.Context, user string, in ConversationCreateInput) (*ConversationView, error) {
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
func (s *ConversationService) reserveSession(ctx context.Context, user string, in ConversationCreateInput, digest string, first *handoffTask) (*conversationapi.Session, error) {
	if s.sbx == nil || s.agents == nil || s.projects == nil || s.env == nil {
		return nil, errors.New("project service unavailable")
	}
	key, err := creationKey(user, in.RequestID)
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
	agentName := strings.TrimSpace(in.AgentName)
	agent, ok := s.agents.Get(agentName)
	if !ok {
		return nil, agentNotFound(agentName)
	}
	if strings.TrimSpace(string(s.sbx.EffectiveAgent(agent).AcpBackend)) == "" {
		return nil, conversationErrParams(http.StatusBadRequest, apperr.AgentNoBackend, "agent %q has no coding CLI configured",
			map[string]any{"agent": agentName}, agentName)
	}
	row, err := s.openingSession(user, in, agent, loc.SpaceRepos)
	if err != nil {
		return nil, err
	}
	row.CreateDigest = digest
	row.ProjectID, row.SpaceID, row.SourceSessionID, row.WorkDir = loc.ProjectID, loc.SpaceID, in.SourceSessionID, loc.Dir
	row.ToolToken, row.ChatID = rand.Text()+rand.Text(), uuid.NewString()
	sb, err := s.env.ProjectSandbox(ctx, user, loc.ProjectID, loc.Repos)
	if err != nil {
		var lim sandboxops.ErrSandboxLimit
		if errors.As(err, &lim) {
			return nil, sandboxLimit(lim)
		}
		return nil, err
	}
	row.SandboxID = sb.ID
	if !starting(sb.Status) {
		row.Status = models.ConversationStatusRunning
	}
	if first == nil {
		err = s.publishSession(ctx, user, loc, func(txCtx context.Context) error {
			return s.CreateSessionWithKey(txCtx, key, row)
		})
	} else {
		err = s.publishHandoff(ctx, loc, key, row, first)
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
	if row.Status == models.ConversationStatusStarting {
		s.syncStartup(row)
	}
	return row, nil
}

func starting(status models.SandboxStatus) bool {
	return status == models.SandboxStatusCreating || status == models.SandboxStatusPulling
}

func (s *ConversationService) syncStartup(row *conversationapi.Session) {
	if sb, err := s.sbx.Get(row.SandboxID); err == nil {
		switch {
		case sb.Status == models.SandboxStatusRunning:
			s.MarkResidentReady(row.ID, sb.ID)
		case sb.Status == models.SandboxStatusError:
			s.MarkResidentStartFailed(row.ID, sb.ID, sb.Error)
		}
	}
}

func (s *ConversationService) openingSession(user string, in ConversationCreateInput, agent agentapi.Agent, snaps []reporef.SessionRepo) (*conversationapi.Session, error) {
	agentName := strings.TrimSpace(in.AgentName)
	effective := agent
	if s.sbx != nil {
		effective = s.sbx.EffectiveAgent(agent)
	}
	effective, err := modelselection.SelectConfiguration(s.db, effective, in.InitialConfigurationID)
	if err != nil {
		return nil, err
	}
	initialConfiguration := effective.ModelBinding.ConfigurationID
	initialModel, err := s.acceptInitialModel(effective, in.InitialModelID)
	if err != nil {
		return nil, err
	}
	serviceTier, err := modelapi.ResolveServiceTier("", &in.ServiceTier, s.serviceTiers(effective, initialModel))
	if err != nil {
		return nil, err
	}
	effort := strings.TrimSpace(in.ReasoningEffort)
	if effort == "" {
		effort = s.configuredOpenCodeEffort(effective, initialModel)
	}
	if err := s.validateReasoningEffort(effective, initialModel, effort); err != nil {
		return nil, err
	}

	now := time.Now()
	return &conversationapi.Session{
		ID: models.ConversationPrefix + uuid.NewString(), UserID: user, Title: conversationTitle(in, agentName), AgentName: agentName,
		AgentLanguage: string(lang.OrDefault(lang.Tag(agent.Language))),
		Repos:         snaps, InitialModelID: initialModel, Status: models.ConversationStatusStarting, LastActiveAt: &now,
		InitialConfigurationID: initialConfiguration, CurrentConfigurationID: initialConfiguration, AppliedConfigurationID: initialConfiguration,
		CurrentModelID: initialModel, AppliedModelID: initialModel,
		CurrentReasoningEffort: effort, AppliedReasoningEffort: effort,
		CurrentServiceTier: serviceTier, AppliedServiceTier: serviceTier,
	}, nil
}

// Rename changes a session title.
func (s *ConversationService) Rename(id, user, title string) (*conversationapi.Session, error) {
	row, err := s.requireWritable(id, user)
	if err != nil {
		return nil, err
	}
	title = strings.TrimSpace(title)
	if title == "" {
		return nil, conversationErr(http.StatusBadRequest, apperr.TitleRequired, "title is required")
	}
	row.Title = truncRunes(title, 60)
	if err := s.UpdateTitle(row.ID, row.Title); err != nil {
		return nil, err
	}
	return row, nil
}

// Delete removes a closed or failed session and its history.
func (s *ConversationService) Delete(ctx context.Context, id, user string) error {
	row, err := s.Require(id, user)
	if err != nil {
		return err
	}
	if row.Status == models.ConversationStatusStarting || row.Status == models.ConversationStatusRunning || row.Status == models.ConversationStatusClosing {
		return conversationErr(http.StatusConflict, apperr.SessionCloseRequired, "close the session before deleting it")
	}
	if err := s.checkSessionIdle(id); err != nil {
		return err
	}
	if err := s.deleteSessionRows(ctx, row); err != nil {
		return err
	}
	s.runtime.Forget(id)
	return nil
}

// PreviewTranscript combines saved messages with the current turn for the
// explicit main-conversation share. Callers must sanitize its event timeline.
func (s *ConversationService) PreviewTranscript(id, user string) ([]ConversationPreviewMessage, bool, error) {
	messages, err := s.previewMessages(id, user)
	if err != nil {
		return messages, false, err
	}
	live, busy := s.PreviewLiveReply(id)
	if live == nil {
		return messages, busy, nil
	}
	for i, message := range messages {
		if "live:"+message.ID != live.ID {
			continue
		}
		// The finished reply may already be saved while the queue is settling.
		for _, next := range messages[i+1:] {
			if next.Role == models.ConversationMessageRoleAssistant {
				return messages, busy, nil
			}
		}
		// Later system messages must not hide the active reply.
		messages = append(messages, ConversationPreviewMessage{})
		copy(messages[i+2:], messages[i+1:])
		messages[i+1] = *live
		break
	}
	return messages, busy, nil
}

// PreviewLiveReply returns the original view of the active public reply.
func (s *ConversationService) PreviewLiveReply(id string) (*ConversationPreviewMessage, bool) {
	reply, busy := s.previewLiveReply(id)
	if reply == nil {
		return nil, busy
	}
	return &ConversationPreviewMessage{ID: reply.id, Role: models.ConversationMessageRoleAssistant, Content: reply.text, Events: reply.events, Execution: reply.execution}, busy
}

// PreviewPending returns the original view of turns waiting in the public chat.
func (s *ConversationService) PreviewPending(id string) []ConversationPreviewMessage {
	pending := s.previewPending(id)
	if pending == nil {
		return nil
	}
	out := make([]ConversationPreviewMessage, 0, len(pending))
	for _, item := range pending {
		out = append(out, ConversationPreviewMessage{ID: item.ID, Role: models.ConversationMessageRoleUser, Content: item.Text,
			Images: item.Images, Annotations: item.Annotations})
	}
	return out
}

// ActiveCount reports sessions with a running or queued turn (maintenance).
func (s *ConversationService) ActiveCount() int {
	return s.runtime.ActiveCount()
}

// Request identifiers are scoped to their owner and never supplied as database IDs.
func creationKey(user, requestID string) (string, error) {
	if requestID == "" {
		return "", nil
	}
	if len(requestID) > 128 || strings.TrimSpace(requestID) == "" {
		return "", conversationErr(http.StatusBadRequest, apperr.RequestConflict, "invalid creation id")
	}
	return conversationops.ContentDigest([2]string{user, requestID})
}

func (s *ConversationService) existingSession(ctx context.Context, key, user, source, digest string) (*conversationapi.Session, error) {
	id, err := s.CreationSessionID(ctx, key)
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
