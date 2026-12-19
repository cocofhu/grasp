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

	projectapi "github.com/cocofhu/grasp/internal/projects/api"

	"github.com/cocofhu/grasp/internal/sandboxops"
	"github.com/cocofhu/grasp/internal/visitmodel"

	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"

	"github.com/cocofhu/grasp/internal/acpchunk"
	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/blob"
	"github.com/cocofhu/grasp/internal/chatsession"
	hostingapi "github.com/cocofhu/grasp/internal/codehosting/api"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/modelconfig"
	modelapi "github.com/cocofhu/grasp/internal/modelconfig/api"
	"github.com/cocofhu/grasp/internal/modelrouting"
	"github.com/cocofhu/grasp/internal/models"
	refapi "github.com/cocofhu/grasp/internal/reference/api"
	repositoryapi "github.com/cocofhu/grasp/internal/repositories/api"
	sandboxrecord "github.com/cocofhu/grasp/internal/sandbox/record"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/solo/workspaceowner"
	"github.com/cocofhu/grasp/internal/soloflow"

	"github.com/google/uuid"

	"gorm.io/gorm"
)

const (
	// soloPrepareTimeout bounds waiting for a cold sandbox (image pull + clone).
	soloPrepareTimeout = 20 * time.Minute
	soloWakeAttempts   = 3
)

// soloWakeRetryDelay separates wake attempts of one turn; tests shrink it.
var soloWakeRetryDelay = 3 * time.Second

// SoloCreateInput reserves an empty conversation. Sending is a separate action.
type SoloCreateInput struct {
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

// SoloSandboxInfo is the sandbox state shown on a session.
type SoloSandboxInfo struct {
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

// SoloSessionView is the API shape of a session.
type SoloSessionView struct {
	models.SoloSession
	Busy    bool             `json:"busy"`
	Waiting int              `json:"waiting"`
	Sandbox *SoloSandboxInfo `json:"sandbox,omitempty"`
	// ArtifactRunID identifies the conversation in the artifact drawer.
	ArtifactRunID    string                    `json:"artifactRunId,omitempty"`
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
	Backend    modelrouting.Backend `json:"backend,omitempty"`
	Model      string               `json:"model,omitempty"`
	Skills     []string             `json:"skills,omitempty"`
	BackupSize int64                `json:"backupSize,omitempty"`
	BackupAt   *time.Time           `json:"backupAt,omitempty"`
}

type soloChatter interface {
	ChatWithTimeout(ctx context.Context, id uint, text string, images []models.PromptImage, timeout time.Duration, execution *models.ChatExecution, onEvent func(json.RawMessage)) (*models.TokenUsage, models.TokenUsageByModel, error)
	Cancel(id uint)
}

type soloAgentCatalog interface {
	Get(name string) (agentapi.Agent, bool)
	Effective(agentapi.Agent) agentapi.Agent
}

// SoloService runs one Agent and a FIFO of turns per session. A project
// shares its sandbox across workspaces, each with its own repository selection.
type SoloService struct {
	projects projectapi.Service
	env      sandboxops.ProjectRuntime
	soloRows
	blobs blob.Store

	sbx          SoloResidents
	agents       soloAgentCatalog
	repositories repositoryapi.Repositories
	chat         soloChatter
	runtime      *soloflow.Runtime[soloChat]
	releasing    sync.Map // concurrent user and recovery attempts, keyed by session ID

	// mu guards the chat registry, github and pausedSandboxes.
	mu     sync.Mutex
	github hostingapi.GitHubReferences
	// pausedSandboxes dedupes paused status pushes until the resident recovers.
	pausedSandboxes  map[uint]bool
	referenceSources refapi.Module
}

type soloChat struct {
	svc      *SoloService
	id       string
	sess     *chatsession.Session[*soloTurn]
	stream   *chatsession.Stream
	streamID string
	// Serialize reading and publishing saved settings so concurrent viewers
	// cannot receive an older selection after a newer one.
	settingsMu sync.Mutex

	// mu guards the running turn's live state below: reset when a turn
	// begins, filled by execute and onAcp, cleared by the turn-end publish,
	// and read by Subscribe and the preview readers.
	mu        sync.Mutex
	phase     SoloPhase
	sandboxID uint
	turnID    string
	reply     sandbox.Reply
	events    acpchunk.EventLog
	execution *models.ChatExecution
}

type soloTurn = soloflow.Turn

// NewSoloService builds the service. sbx may be nil in tests that only touch
// persistence.
func NewSoloService(db *gorm.DB, sbx SoloResidents, agents soloAgentCatalog, repositories repositoryapi.Repositories) *SoloService {
	s := &SoloService{
		soloRows: newSoloRows(db), sbx: sbx, agents: agents, repositories: repositories,
		pausedSandboxes: map[uint]bool{},
	}
	s.runtime = s.newSoloRuntime()
	if sbx != nil {

		sbx.SetSoloSandboxDestroyHook(s.onSandboxGone)
		sbx.SetSoloSandboxRecoveredHook(s.onSandboxRecovered)
		sbx.SetSoloSandboxPausedHook(s.onSandboxPaused)
		sbx.SetSoloBusyLookup(func(id uint) bool {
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

// SetBlobStore wires attachment externalization for Solo turns.
func (s *SoloService) SetBlobStore(store blob.Store) { s.blobs = store }

// SetChatterForTest replaces the sandbox chat backend.
func (s *SoloService) SetChatterForTest(c soloChatter) { s.chat = c }

func (s *SoloService) Repositories() repositoryapi.Repositories { return s.repositories }

// ActiveRepositorySessionCount counts active Solo sessions with this repository.
func (s *SoloService) ActiveRepositorySessionCount(id string) int {
	active, _ := workspaceowner.ActiveRepositorySessions(s.db, id)
	return len(active)
}

// ResourceSandbox resolves the current artifact namespace of an owned session.
func (s *SoloService) ResourceSandbox(id, user string) (models.Sandbox, error) {
	var sb models.Sandbox
	row, err := s.Require(id, user)
	if err != nil || row.SandboxID == 0 {
		return sb, err
	}
	resident, err := s.residentRecords.Get(row.SandboxID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return sb, nil
	}
	if err != nil {
		return sb, err
	}
	if resident.ProjectID == nil || *resident.ProjectID != row.ProjectID || resident.ProjectOwner != user {
		return sb, soloErr(http.StatusNotFound, apperr.SessionNotFound, "session resource unavailable")
	}
	sb = models.Sandbox(*resident)
	sb.ThreadID, sb.RunID, sb.Profile, sb.PreviewArtifact = row.ID, row.ID, row.AgentName, row.PreviewArtifact
	return sb, nil
}

// acceptInitialModel checks a Solo start selection against the Agent's current
// model configuration. Empty means the primary model. The configuration itself
// is never updated.
func (s *SoloService) acceptInitialModel(agent agentapi.Agent, requested string) (string, error) {
	requested = strings.TrimSpace(requested)
	if requested == "" {
		return "", nil
	}
	if agent.ModelBinding == nil || agent.ModelBinding.Kind != modelrouting.BindingConfiguration || strings.TrimSpace(agent.ModelBinding.ConfigurationID) == "" {
		return "", modelNotInConfiguration()
	}
	configuration, err := modelconfig.NewConfigurations(s.db).Get(agent.ModelBinding.ConfigurationID)
	if err != nil || configuration.State != modelrouting.RoutingActive || configuration.Backend != modelrouting.Backend(strings.TrimSpace(string(agent.AcpBackend))) {
		return "", modelNotInConfiguration()
	}
	if !modelrouting.AcceptsConfiguredModel(configuration.Binding, requested) {
		return "", modelNotInConfiguration()
	}
	if configuration.Binding.Kind == modelrouting.BindingConnection {
		connection, connErr := modelconfig.NewConnections(s.db).Get(configuration.Binding.ConnectionID)
		if connErr != nil || !modelrouting.ModelInCatalog(connection, requested) {
			return "", modelUnavailable()
		}
	}
	if requested == strings.TrimSpace(configuration.Binding.ModelID) {
		return "", nil
	}
	return requested, nil
}

func (s *SoloService) agentMeta(name string) (backend modelrouting.Backend, model string) {
	if s.agents == nil {
		return modelrouting.BackendUnset, ""
	}
	a, ok := s.agents.Get(name)
	if !ok {
		return modelrouting.BackendUnset, ""
	}
	if s.sbx != nil {
		a = s.sbx.EffectiveAgent(a)
	}
	return a.AcpBackend, strings.TrimSpace(a.Env["ACP_BRIDGE_MODEL"])
}

func (s *SoloService) populateAgentView(ctx context.Context, v *SoloSessionView, live bool) {
	row := &v.SoloSession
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
	v.Skills = soloSkills(agent.Files)

	selected, err := s.sessionAgent(row)
	if err != nil {
		v.Backend, v.Model = modelrouting.BackendUnset, ""
		return
	}
	v.Backend = selected.AcpBackend
	if cfg, err := modelconfig.NewConfigurations(s.db).Get(selected.ModelBinding.ConfigurationID); err == nil {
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

// soloLiveViewBudget bounds every guest probe behind one session detail read.
// A busy or unreachable sandbox must not hold the saved session and history
// hostage: once it is spent the view keeps the persisted values and reports
// the container status as unknown.
var soloLiveViewBudget = 3 * time.Second

func (s *SoloService) view(ctx context.Context, row *models.SoloSession, live bool) SoloSessionView {
	if live {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, soloLiveViewBudget)
		defer cancel()
	}
	v := SoloSessionView{SoloSession: *row, ReasoningEfforts: []string{}, ServiceTiers: s.ServiceTiers(row)}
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
	v.ArtifactRunID = row.ID
	if point, ok := sb.LatestRecoveryPoint(); ok {
		v.BackupSize, v.BackupAt = point.Size, &point.CreatedAt
	}
	info := &SoloSandboxInfo{
		ID: sb.ID, Name: sb.Name, Status: sb.Status, Error: sb.Error,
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
			info.Paused = row.Status == models.SoloStatusRunning &&
				(gv.ContainerStatus == models.SandboxObservationExited || gv.ContainerStatus == models.SandboxObservationStopped)
		}
	}
	v.Sandbox = info
	return v
}

// List returns the user's sessions, newest activity first. status filters
// to "active" (starting/running) when set.
func (s *SoloService) List(ctx context.Context, user, status string) ([]SoloSessionView, error) {
	rows, err := s.ListOwned(user, status == SoloListFilterActive)
	if err != nil {
		return nil, err
	}
	out := make([]SoloSessionView, 0, len(rows))
	for i := range rows {
		out = append(out, s.view(ctx, &rows[i], false))
	}
	return out, nil
}

// Get returns one session with live sandbox state, bounded by
// soloLiveViewBudget.
func (s *SoloService) Get(ctx context.Context, id, user string) (*SoloSessionView, error) {
	row, err := s.Require(id, user)
	if err != nil {
		return nil, err
	}
	v := s.view(ctx, row, true)
	return &v, nil
}

func soloTitle(in SoloCreateInput, agent string) string {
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

func (s *SoloService) SetProjects(projects projectapi.Service, env sandboxops.ProjectRuntime) {
	s.projects, s.env = projects, env
}

func (s *SoloService) resolveSessionLocation(ctx context.Context, user string, in SoloCreateInput) (projectapi.Location, error) {
	loc, err := s.projects.Resolve(ctx, user, in.ProjectID, in.SpaceID)
	if err != nil {
		return projectapi.Location{}, err
	}
	if !loc.Ready {
		return projectapi.Location{}, soloErr(http.StatusConflict, apperr.RequestConflict, "workspace is not ready")
	}
	if in.SourceSessionID != "" {
		source, err := s.requireWritable(in.SourceSessionID, user)
		if err != nil {
			return projectapi.Location{}, err
		}
		if source.ProjectID != loc.ProjectID {
			return projectapi.Location{}, soloErr(http.StatusConflict, apperr.RequestConflict, "source belongs to another project")
		}
	}
	return loc, nil
}

// Creation is idempotent even when the response is lost before the first
// message is sent. The key is scoped to the authenticated account.
func (s *SoloService) Create(ctx context.Context, user string, in SoloCreateInput) (*SoloSessionView, error) {
	digest, err := soloflow.ContentDigest(in)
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
func (s *SoloService) reserveSession(ctx context.Context, user string, in SoloCreateInput, digest string, first *handoffTask) (*models.SoloSession, error) {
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
		return nil, soloErrParams(http.StatusBadRequest, apperr.AgentNoBackend, "agent %q has no coding CLI configured",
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
		row.Status = models.SoloStatusRunning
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
	if row.Status == models.SoloStatusStarting {
		s.syncStartup(row)
	}
	return row, nil
}

func starting(status models.SandboxStatus) bool {
	return status == models.SandboxStatusCreating || status == models.SandboxStatusPulling
}

func (s *SoloService) syncStartup(row *models.SoloSession) {
	if sb, err := s.sbx.Get(row.SandboxID); err == nil {
		switch {
		case sb.Status == models.SandboxStatusRunning:
			s.MarkResidentReady(row.ID, sb.ID)
		case sb.Status == models.SandboxStatusError:
			s.MarkResidentStartFailed(row.ID, sb.ID, sb.Error)
		}
	}
}

func (s *SoloService) openingSession(user string, in SoloCreateInput, agent agentapi.Agent, snaps []models.SessionRepo) (*models.SoloSession, error) {
	agentName := strings.TrimSpace(in.AgentName)
	effective := agent
	if s.sbx != nil {
		effective = s.sbx.EffectiveAgent(agent)
	}
	effective, err := visitmodel.SelectConfiguration(s.db, effective, in.InitialConfigurationID)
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
	return &models.SoloSession{
		ID: models.SoloArtifactRunPrefix + uuid.NewString(), UserID: user, Title: soloTitle(in, agentName), AgentName: agentName,
		AgentLanguage: string(lang.OrDefault(lang.Tag(agent.Language))),
		Repos:         snaps, InitialModelID: initialModel, Status: models.SoloStatusStarting, LastActiveAt: &now,
		InitialConfigurationID: initialConfiguration, CurrentConfigurationID: initialConfiguration, AppliedConfigurationID: initialConfiguration,
		CurrentModelID: initialModel, CurrentModelSet: true,
		AppliedModelID: initialModel, AppliedModelSet: true,
		CurrentReasoningEffort: effort, AppliedReasoningEffort: effort,
		CurrentServiceTier: serviceTier, AppliedServiceTier: serviceTier,
	}, nil
}

// Rename changes a session title.
func (s *SoloService) Rename(id, user, title string) (*models.SoloSession, error) {
	row, err := s.requireWritable(id, user)
	if err != nil {
		return nil, err
	}
	title = strings.TrimSpace(title)
	if title == "" {
		return nil, soloErr(http.StatusBadRequest, apperr.TitleRequired, "title is required")
	}
	row.Title = truncRunes(title, 60)
	if err := s.UpdateTitle(row.ID, row.Title); err != nil {
		return nil, err
	}
	return row, nil
}

// SetKeepAlive turns automatic idle reclaim off or back on for the session's
// environment. Turning it back on restarts the full idle interval. A stopped
// environment stays stopped and uses the choice when it resumes.
func (s *SoloService) SetKeepAlive(ctx context.Context, id, user string, on bool) (*SoloSessionView, error) {
	row, err := s.requireWritable(id, user)
	if err != nil {
		return nil, err
	}
	if row.Status == models.SoloStatusClosed {
		return nil, sessionClosed()
	}
	if err := s.UpdateKeepAlive(row.ID, on); err != nil {
		return nil, err
	}
	if !on && row.SandboxID != 0 {
		s.sbx.MarkModelActivity(row.SandboxID)
	}
	return s.Get(ctx, id, user)
}

// Delete removes a closed or failed session and its history.
func (s *SoloService) Delete(ctx context.Context, id, user string) error {
	row, err := s.Require(id, user)
	if err != nil {
		return err
	}
	if row.Status == models.SoloStatusStarting || row.Status == models.SoloStatusRunning || row.Status == models.SoloStatusStopping {
		return soloErr(http.StatusConflict, apperr.SessionCloseRequired, "close the session before deleting it")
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
func (s *SoloService) PreviewTranscript(id, user string) ([]SoloPreviewMessage, bool, error) {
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
			if next.Role == models.SoloMessageRoleAssistant {
				return messages, busy, nil
			}
		}
		// Later system messages must not hide the active reply.
		messages = append(messages, SoloPreviewMessage{})
		copy(messages[i+2:], messages[i+1:])
		messages[i+1] = *live
		break
	}
	return messages, busy, nil
}

// PreviewLiveReply returns the original view of the active public reply.
func (s *SoloService) PreviewLiveReply(id string) (*SoloPreviewMessage, bool) {
	reply, busy := s.previewLiveReply(id)
	if reply == nil {
		return nil, busy
	}
	return &SoloPreviewMessage{ID: reply.id, Role: models.SoloMessageRoleAssistant, Content: reply.text, Events: reply.events, Execution: reply.execution}, busy
}

// PreviewPending returns the original view of turns waiting in the public chat.
func (s *SoloService) PreviewPending(id string) []SoloPreviewMessage {
	pending := s.previewPending(id)
	if pending == nil {
		return nil
	}
	out := make([]SoloPreviewMessage, 0, len(pending))
	for _, item := range pending {
		out = append(out, SoloPreviewMessage{ID: item.ID, Role: models.SoloMessageRoleUser, Content: item.Text,
			Images: item.Images, Annotations: item.Annotations})
	}
	return out
}

// ActiveCount reports sessions with a running or queued turn (maintenance).
func (s *SoloService) ActiveCount() int {
	return s.runtime.ActiveCount()
}

// Request identifiers are scoped to their owner and never supplied as database IDs.
func creationKey(user, requestID string) (string, error) {
	if requestID == "" {
		return "", nil
	}
	if len(requestID) > 128 || strings.TrimSpace(requestID) == "" {
		return "", soloErr(http.StatusBadRequest, apperr.RequestConflict, "invalid creation id")
	}
	return soloflow.ContentDigest([2]string{user, requestID})
}

func (s *SoloService) existingSession(ctx context.Context, key, user, source, digest string) (*models.SoloSession, error) {
	id, err := s.CreationSessionID(ctx, key)
	if err != nil || id == "" {
		return nil, err
	}
	prev, err := s.Require(id, user)
	if err != nil {
		return nil, err
	}
	if prev.CreateDigest != digest || prev.SourceSessionID != source {
		return nil, soloErr(http.StatusConflict, apperr.RequestConflict, "creation id already used")
	}
	return prev, nil
}
