package services

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/blob"
	"github.com/cocofhu/grasp/internal/chatcmd"
	"github.com/cocofhu/grasp/internal/chatsession"
	hostingapi "github.com/cocofhu/grasp/internal/codehosting/api"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/modelrouting"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	"github.com/cocofhu/grasp/internal/reference"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/solo/workspaceowner"
	"github.com/cocofhu/grasp/internal/workspacechanges"
	changesapi "github.com/cocofhu/grasp/internal/workspacechanges/api"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
	"gorm.io/gorm"
)

const (
	// soloPrepareTimeout bounds waiting for a cold sandbox (image pull + clone).
	soloPrepareTimeout = 20 * time.Minute
	soloWakeAttempts   = 3
	soloQueueCapacity  = 16
	soloStreamBuffer   = 4096
)

// soloWakeRetryDelay separates wake attempts of one turn; tests shrink it.
var soloWakeRetryDelay = 3 * time.Second

// SoloCreateInput starts a session. Repos is the ordered selection; an empty
// list starts an empty workspace.
type SoloCreateInput struct {
	AgentName              string               `json:"agentName"`
	Repos                  []SoloRepoChoice     `json:"repos"`
	Title                  string               `json:"title"`
	Text                   string               `json:"text"`
	Images                 []models.PromptImage `json:"images"`
	References             []ReferenceInput     `json:"references,omitempty"`
	InitialModelID         string               `json:"initialModelId,omitempty"`
	InitialConfigurationID string               `json:"initialConfigurationId,omitempty"`
	ReasoningEffort        string               `json:"reasoningEffort,omitempty"`
	ServiceTier            string               `json:"serviceTier,omitempty"`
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
	// ArtifactRunID is the run-scoped namespace used by the Agent's artifact
	// MCP. It is exposed so Solo can render the same artifact drawer as a
	// workflow conversation.
	ArtifactRunID    string                    `json:"artifactRunId,omitempty"`
	Capabilities     *models.AgentCapabilities `json:"capabilities,omitempty"`
	ReasoningEfforts []string                  `json:"reasoningEfforts"`
	// DefaultReasoningEffort is the listed level the tool itself runs the
	// model at, when its catalog names one.
	DefaultReasoningEffort string   `json:"defaultReasoningEffort,omitempty"`
	ServiceTiers           []string `json:"serviceTiers"`
	Steerable              bool     `json:"steerable,omitempty"`
	// IdleReclaimExempt marks Docker/Kubernetes environments, which idle time
	// never releases; keep-alive does not apply to them.
	IdleReclaimExempt bool `json:"idleReclaimExempt,omitempty"`
	// Backend and Model describe the Agent CLI for display.
	Backend    models.AcpBackend `json:"backend,omitempty"`
	Model      string            `json:"model,omitempty"`
	Skills     []string          `json:"skills,omitempty"`
	BackupSize int64             `json:"backupSize,omitempty"`
	BackupAt   *time.Time        `json:"backupAt,omitempty"`
}

// SoloEnvEntry is one injected env key and where it came from.
type SoloEnvEntry struct {
	Key    string    `json:"key"`
	Source EnvSource `json:"source"`
}

type soloChatter interface {
	ChatWithTimeout(ctx context.Context, id uint, text string, images []models.PromptImage, timeout time.Duration, execution *models.ChatExecution, onEvent func(json.RawMessage)) (*models.TokenUsage, models.TokenUsageByModel, error)
	Cancel(id uint)
}

// SoloService runs Solo sessions: one Agent, an optional project, a resident
// sandbox and a FIFO of chat turns per session.
type SoloService struct {
	blobs blob.Store
	db    *gorm.DB

	sbx      *SandboxService
	agents   *AgentService
	projects *ProjectService
	chat     soloChatter
	// modelAlign overrides the sandbox when tests need to record or fail a
	// switch without calling the bridge. Nil uses the sandbox service.
	modelAlign soloModelAligner
	pending    *chatsession.PendingStore
	restoreMu  sync.Mutex
	// deferredRestores holds persisted queues until their resident is ready.
	deferredRestores map[string]bool
	restoreEnabled   bool

	// mu guards chats, github and pausedSandboxes.
	mu     sync.Mutex
	chats  map[string]*soloChat
	github hostingapi.GitHubReferences
	// pausedSandboxes dedupes paused status pushes until the resident recovers.
	pausedSandboxes  map[uint]bool
	referenceSources *reference.Module
}

type soloChat struct {
	svc    *SoloService
	id     string
	sess   *chatsession.Session[*soloTurn]
	stream *chatsession.Stream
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
	events    soloEventLog
	execution *models.ChatExecution
}

type soloTurn struct {
	ID            string
	Text          string
	Images        []models.PromptImage
	Annotations   []models.ReactAnnotation `json:",omitempty"`
	PreviewShared bool                     `json:",omitempty"`
	Command       chatcmd.Command          `json:",omitzero"`
	// References were validated at send time; Solo anchors are pinned when
	// the turn begins.
	References []models.MessageReference `json:",omitempty"`
}

// joinsRunningTurn reports whether the turn is plain input the running turn
// can take as is. Commands, references and preview picks are rendered and
// recorded per turn, so they run as a turn of their own.
func (q *soloTurn) joinsRunningTurn() bool {
	return q.Command.Name == "" && len(q.References) == 0 && len(q.Annotations) == 0 && !q.PreviewShared
}

// NewSoloService builds the service. sbx may be nil in tests that only touch
// persistence.
func NewSoloService(db *gorm.DB, sbx *SandboxService, agents *AgentService, projects *ProjectService) *SoloService {
	s := &SoloService{db: db, sbx: sbx, agents: agents, projects: projects, chats: map[string]*soloChat{},
		pending: chatsession.NewPendingStore(db), pausedSandboxes: map[uint]bool{}}
	s.referenceSources = newReferenceModule(s, nil)
	// Protect saved queues before HTTP accepts messages. They must not be
	// overwritten by a newly opened in-memory FIFO while residents recover.
	if _, keys, err := s.pending.Load(soloPendingSurface); err == nil {
		s.deferredRestores = map[string]bool{}
		for _, id := range keys {
			s.deferredRestores[id] = true
		}
	}
	if sbx != nil {
		s.chat = sbx
		sbx.SetSoloSandboxDestroyHook(s.onSandboxGone)
		sbx.SetSoloSandboxRecoveredHook(s.onSandboxRecovered)
		sbx.SetSoloSandboxPausedHook(s.onSandboxPaused)
		sbx.soloBusy = func(id uint) bool {
			var row models.SoloSession
			if db.Where("sandbox_id = ?", id).First(&row).Error != nil {
				return false
			}
			if c := s.lookup(row.ID); c != nil {
				sn := c.sess.Snapshot()
				if sn.Busy || sn.Waiting > 0 {
					return true
				}
			}
			s.restoreMu.Lock()
			pending := s.deferredRestores[row.ID]
			s.restoreMu.Unlock()
			return pending
		}
	}
	// In-flight stops are reconciled by the common recovery worker after the
	// backup store is wired; never assume that a paused snapshot is durable.
	return s
}

// SetBlobStore wires attachment externalization for Solo turns.
func (s *SoloService) SetBlobStore(store blob.Store) { s.blobs = store }

// SetChatterForTest replaces the sandbox chat backend.
func (s *SoloService) SetChatterForTest(c soloChatter) { s.chat = c }

// SetModelAlignerForTest replaces the sandbox model switch.
func (s *SoloService) SetModelAlignerForTest(a soloModelAligner) { s.modelAlign = a }

// Projects exposes the project store.
func (s *SoloService) Projects() *ProjectService { return s.projects }

func (s *SoloService) load(id string) (*models.SoloSession, error) {
	var row models.SoloSession
	if err := s.db.Where("id = ?", strings.TrimSpace(id)).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, soloErr(http.StatusNotFound, apperr.SessionNotFound, "solo session not found")
		}
		return nil, err
	}
	return &row, nil
}

// Require loads a session owned by user.
func (s *SoloService) Require(id, user string) (*models.SoloSession, error) {
	row, err := s.load(id)
	if err != nil {
		return nil, err
	}
	if row.UserID != user {
		return nil, soloErr(http.StatusNotFound, apperr.SessionNotFound, "solo session not found")
	}
	return row, nil
}

// ResourceSandbox resolves the current artifact namespace of an owned session.
func (s *SoloService) ResourceSandbox(id, user string) (models.Sandbox, error) {
	var sb models.Sandbox
	row, err := s.Require(id, user)
	if err != nil || row.SandboxID == 0 {
		return sb, err
	}
	err = s.db.First(&sb, "id = ? AND thread_id = ? AND purpose = ?", row.SandboxID, row.ID, models.SandboxPurposeSolo).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return sb, nil
	}
	return sb, err
}

// acceptInitialModel checks a Solo start selection against the Agent's current
// model configuration. Empty means the primary model. The configuration itself
// is never updated.
func (s *SoloService) acceptInitialModel(agent Agent, requested string) (string, error) {
	requested = strings.TrimSpace(requested)
	if requested == "" {
		return "", nil
	}
	if agent.ModelBinding == nil || agent.ModelBinding.Kind != models.ModelBindingConfiguration || strings.TrimSpace(agent.ModelBinding.ConfigurationID) == "" {
		return "", modelNotInConfiguration()
	}
	configuration, err := NewModelConfigurationService(s.db).Get(agent.ModelBinding.ConfigurationID)
	if err != nil || configuration.State != models.ModelRoutingStateActive || configuration.Backend != models.AcpBackend(strings.TrimSpace(string(agent.AcpBackend))) {
		return "", modelNotInConfiguration()
	}
	if !modelrouting.AcceptsConfiguredModel(configuration.Binding, requested) {
		return "", modelNotInConfiguration()
	}
	if configuration.Binding.Kind == models.ModelBindingConnection {
		connection, connErr := NewModelConnectionService(s.db).Get(configuration.Binding.ConnectionID)
		if connErr != nil || !modelrouting.ModelInCatalog(connection, requested) {
			return "", modelUnavailable()
		}
	}
	if requested == strings.TrimSpace(configuration.Binding.ModelID) {
		return "", nil
	}
	return requested, nil
}

func (s *SoloService) agentMeta(name string) (backend models.AcpBackend, model string) {
	if s.agents == nil {
		return models.AcpBackendUnset, ""
	}
	a, ok := s.agents.Get(name)
	if !ok {
		return models.AcpBackendUnset, ""
	}
	if s.sbx != nil {
		a = s.sbx.effectiveAgent(a)
	}
	return a.AcpBackend, strings.TrimSpace(a.Env["ACP_BRIDGE_MODEL"])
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
	v.Backend, v.Model = s.agentMeta(row.AgentName)
	if s.agents != nil {
		if agent, ok := s.agents.Get(row.AgentName); ok {
			if agent.Capabilities != nil {
				v.Capabilities = agent.Capabilities.Clone()
			}
			if s.sbx != nil {
				agent = s.sbx.effectiveAgent(agent)
			}
			v.Skills = soloSkills(agent.Files)
			if selected, err := s.sessionAgent(row); err == nil {
				agent = selected
				v.Backend = selected.AcpBackend
				if cfg, err := NewModelConfigurationService(s.db).Get(selected.ModelBinding.ConfigurationID); err == nil {
					v.Model = cfg.Binding.ModelID
				}
				if choices := s.reasoningEfforts(agent, chatModelID(row)); choices != nil {
					v.ReasoningEfforts = choices
				}
				if live {
					if choices := s.liveReasoningEfforts(ctx, row, agent, chatModelID(row)); choices != nil {
						v.ReasoningEfforts = choices
					}
				}
				if def := s.toolDefaultEffort(agent, chatModelID(row)); slices.Contains(v.ReasoningEfforts, def) {
					v.DefaultReasoningEffort = def
				}
			} else {
				v.Backend, v.Model = models.AcpBackendUnset, ""
			}
		}
	}
	if c := s.lookup(row.ID); c != nil {
		sn := c.sess.Snapshot()
		v.Busy, v.Waiting = sn.Busy, sn.Waiting
	}
	if row.SandboxID != 0 && s.sbx != nil {
		v.Steerable = s.sbx.SupportsSteer(row.SandboxID)
	}
	if row.SandboxID == 0 || s.sbx == nil {
		return v
	}
	sb, err := s.sbx.Get(row.SandboxID)
	if err != nil {
		return v
	}
	v.ArtifactRunID = sb.RunID
	if point, ok := latestRecoveryPoint(sb); ok {
		v.BackupSize, v.BackupAt = point.Size, &point.CreatedAt
	}
	v.IdleReclaimExempt = s.sbx.knownIdleReclaimExempt(sb)
	info := &SoloSandboxInfo{
		ID: sb.ID, Name: sb.Name, Status: sb.Status, Error: sb.Error,
		HasCodeServer: sb.CodeServerPort > 0, CreatedAt: sb.CreatedAt.Format(time.RFC3339),
		ModelActiveAt: sb.ModelActiveAt, ExternalSessions: s.sbx.ExternalSessions(sb.ID),
	}
	if kind, ok := s.sbx.cachedRecoveryKind(sb); ok {
		info.RecoveryKind = kind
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
	q := s.db.Where("user_id = ?", user)
	if status == SoloListFilterActive {
		q = q.Where("status IN ?", []models.SoloStatus{models.SoloStatusStarting, models.SoloStatusRunning,
			models.SoloStatusStopping, models.SoloStatusStopped})
	}
	var rows []models.SoloSession
	if err := q.Order("updated_at desc").Limit(200).Find(&rows).Error; err != nil {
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
	if t := strings.Join(strings.Fields(in.Text), " "); t != "" {
		return truncRunes(t, 30)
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

// Create persists a session, opens its resident sandbox and queues the first
// message (if any) to run once the sandbox is ready.
func (s *SoloService) Create(ctx context.Context, user string, in SoloCreateInput) (*SoloSessionView, error) {
	if s.sbx == nil || s.agents == nil {
		return nil, errors.New("solo unavailable")
	}
	agentName := strings.TrimSpace(in.AgentName)
	agent, ok := s.agents.Get(agentName)
	if !ok {
		return nil, agentNotFound(agentName)
	}
	if strings.TrimSpace(string(s.sbx.effectiveAgent(agent).AcpBackend)) == "" {
		return nil, soloErrParams(http.StatusBadRequest, apperr.AgentNoBackend, "agent %q has no coding CLI configured",
			map[string]any{"agent": agentName}, agentName)
	}
	snaps, err := s.projects.Snapshot(in.Repos)
	if err != nil {
		return nil, err
	}
	effective := agent
	if s.sbx != nil {
		effective = s.sbx.effectiveAgent(agent)
	}
	effective, err = selectSoloConfiguration(s.db, effective, in.InitialConfigurationID)
	if err != nil {
		return nil, err
	}
	initialConfiguration := effective.ModelBinding.ConfigurationID
	initialModel, err := s.acceptInitialModel(effective, in.InitialModelID)
	if err != nil {
		return nil, err
	}
	serviceTier, err := resolveServiceTier("", &in.ServiceTier, s.serviceTiers(effective, initialModel))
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

	first := &soloTurn{Text: in.Text, Images: in.Images}
	if err := s.prepareSoloCommand(agentName, first, len(in.References) > 0); err != nil {
		return nil, err
	}
	now := time.Now()
	row := &models.SoloSession{
		ID: uuid.NewString(), UserID: user, Title: soloTitle(in, agentName), AgentName: agentName,
		AgentLanguage: string(lang.OrDefault(lang.Tag(agent.Language))),
		Repos:         snaps, InitialModelID: initialModel, Status: models.SoloStatusStarting, LastActiveAt: &now,
		InitialConfigurationID: initialConfiguration, CurrentConfigurationID: initialConfiguration, AppliedConfigurationID: initialConfiguration,
		CurrentModelID: initialModel, CurrentModelSet: true,
		AppliedModelID: initialModel, AppliedModelSet: true,
		CurrentReasoningEffort: effort, AppliedReasoningEffort: effort,
		CurrentServiceTier: serviceTier, AppliedServiceTier: serviceTier,
	}
	// Checked before anything is created so a bad pick costs no sandbox.
	references, err := s.prepareReferences(ctx, row, in.References)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(in.Title) == "" && strings.TrimSpace(in.Text) == "" && len(references) > 0 {
		row.Title = truncRunes("@"+references[0].Title, 30)
	}
	if err := s.db.Create(row).Error; err != nil {
		return nil, err
	}
	if err := s.openSandbox(ctx, row); err != nil {
		s.db.Delete(&models.SoloSession{}, "id = ?", row.ID)
		var lim ErrSandboxLimit
		if errors.As(err, &lim) {
			return nil, sandboxLimit(lim)
		}
		return nil, err
	}
	for _, repo := range snaps {
		s.projects.Touch(repo.ProjectID)
	}
	if strings.TrimSpace(in.Text) != "" || len(in.Images) > 0 || len(references) > 0 {
		first.References = references
		if _, err := s.enqueueTurn(row.ID, first); err != nil {
			log.Warn().Err(err).Str("session", row.ID).Msg("solo first message enqueue failed")
		}
	}
	return s.Get(ctx, row.ID, user)
}

// Rename changes a session title.
func (s *SoloService) Rename(id, user, title string) (*models.SoloSession, error) {
	row, err := s.Require(id, user)
	if err != nil {
		return nil, err
	}
	title = strings.TrimSpace(title)
	if title == "" {
		return nil, soloErr(http.StatusBadRequest, apperr.TitleRequired, "title is required")
	}
	row.Title = truncRunes(title, 60)
	if err := s.db.Model(&models.SoloSession{}).Where("id = ?", row.ID).Update("title", row.Title).Error; err != nil {
		return nil, err
	}
	return row, nil
}

// SetKeepAlive turns automatic idle reclaim off or back on for the session's
// environment. Turning it back on restarts the full idle interval. A stopped
// environment stays stopped and uses the choice when it resumes.
func (s *SoloService) SetKeepAlive(ctx context.Context, id, user string, on bool) (*SoloSessionView, error) {
	row, err := s.Require(id, user)
	if err != nil {
		return nil, err
	}
	if row.Status == models.SoloStatusClosed {
		return nil, sessionClosed()
	}
	if err := s.db.Model(&models.SoloSession{}).Where("id = ?", row.ID).Update("keep_alive", on).Error; err != nil {
		return nil, err
	}
	if !on && row.SandboxID != 0 {
		s.sbx.MarkModelActivity(row.SandboxID)
	}
	return s.Get(ctx, id, user)
}

// Close stops turns, destroys the sandbox and keeps the history read-only.
func (s *SoloService) Close(ctx context.Context, id, user string) (*SoloSessionView, error) {
	row, err := s.Require(id, user)
	if err != nil {
		return nil, err
	}
	if row.Status == models.SoloStatusClosed {
		return s.Get(ctx, id, user)
	}
	now := time.Now()
	s.db.Model(&models.SoloSession{}).Where("id = ?", id).
		Updates(map[string]any{"status": models.SoloStatusClosed, "closed_at": &now, "error": ""})
	if c := s.lookup(id); c != nil {
		c.sess.Cancel(true)
	}
	s.clearDeferredQueue(id)
	cleanupErr := s.destroySandbox(ctx, row.SandboxID)
	if cleanupErr != nil {
		s.db.Model(&models.SoloSession{}).Where("id = ?", id).Update("error", failureText(row.Language(), prompts.NewError(prompts.StatusCloseCleanupPending, prompts.Args{"Detail": cleanupErr})))
		s.appendSystem(id, prompts.StatusCloseCleaning, nil)
	} else {
		s.appendSystem(id, prompts.StatusClosedReleased, nil)
	}
	s.publishStatus(id)
	return s.Get(ctx, id, user)
}

// Restart opens a fresh sandbox for a closed or failed session. The next turn
// carries a summary of the history because the CLI session is gone.
func (s *SoloService) Restart(ctx context.Context, id, user string) (*SoloSessionView, error) {
	row, err := s.Require(id, user)
	if err != nil {
		return nil, err
	}
	if row.Status == models.SoloStatusStarting || row.Status == models.SoloStatusRunning || row.Status == models.SoloStatusStopping {
		return nil, soloErr(http.StatusConflict, apperr.SessionActive, "session is still running")
	}
	if _, ok := s.agents.Get(row.AgentName); !ok {
		return nil, agentNotFound(row.AgentName)
	}
	if err := s.destroySandbox(ctx, row.SandboxID); err != nil {
		return nil, err
	}
	var msgCount int64
	s.db.Model(&models.SoloMessage{}).Where("session_id = ? AND role <> ?", id, "system").Count(&msgCount)
	now := time.Now()
	s.db.Model(&models.SoloSession{}).Where("id = ?", id).Updates(map[string]any{
		"restarts": row.Restarts + 1, "needs_preamble": msgCount > 0, "closed_at": nil,
		"last_active_at": &now, "sandbox_id": 0,
	})
	row.Restarts++
	if err := s.openSandbox(ctx, row); err != nil {
		s.db.Model(&models.SoloSession{}).Where("id = ?", id).
			Updates(map[string]any{"status": models.SoloStatusError, "error": failureText(row.Language(), err)})
		s.publishStatus(id)
		var lim ErrSandboxLimit
		if errors.As(err, &lim) {
			return nil, sandboxLimit(lim)
		}
		return nil, err
	}
	s.appendSystem(id, prompts.StatusRestarted, nil)
	s.publishStatus(id)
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
	if err := s.destroySandbox(ctx, row.SandboxID); err != nil {
		return err
	}
	s.mu.Lock()
	delete(s.chats, id)
	s.mu.Unlock()
	return s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Delete(&models.SoloMessage{}, "session_id = ?", id).Error; err != nil {
			return err
		}
		if err := workspacechanges.Deletion(tx, workspaceowner.Lock).DeleteOwner(ctx, changesapi.SoloOwner, id); err != nil {
			return err
		}
		return tx.Delete(&models.SoloSession{}, "id = ?", id).Error
	})
}

// Messages returns the persisted history in order.
func (s *SoloService) Messages(id, user string) ([]models.SoloMessage, error) {
	if _, err := s.Require(id, user); err != nil {
		return nil, err
	}
	var rows []models.SoloMessage
	err := s.db.Where("session_id = ?", id).Order("created_at asc").Find(&rows).Error
	foldSavedReplies(rows)
	return rows, err
}

// SoloMessagePage is one page of a session's history, oldest first.
type SoloMessagePage struct {
	Messages []models.SoloMessage `json:"messages"`
	// HasMore reports older messages before the page.
	HasMore bool `json:"hasMore"`
}

// MessagePage reads at most limit messages that precede the message before
// (the latest ones when before is empty). A page does not open on a reply
// whose user message is older, so a turn stays on one page. An unknown before
// has nothing older.
func (s *SoloService) MessagePage(id, user, before string, limit int) (SoloMessagePage, error) {
	page := SoloMessagePage{Messages: []models.SoloMessage{}}
	if _, err := s.Require(id, user); err != nil {
		return page, err
	}
	limit = min(max(limit, 2), soloMessagePageMax)
	q := s.db.Where("session_id = ?", id)
	if before != "" {
		var anchor models.SoloMessage
		if err := s.db.Select("id", "created_at").Where("session_id = ? AND id = ?", id, before).Limit(1).Find(&anchor).Error; err != nil || anchor.ID == "" {
			return page, err
		}
		q = q.Where("created_at < ? OR (created_at = ? AND id < ?)", anchor.CreatedAt, anchor.CreatedAt, anchor.ID)
	}
	var rows []models.SoloMessage
	if err := q.Order("created_at desc, id desc").Limit(limit + 1).Find(&rows).Error; err != nil {
		return page, err
	}
	if len(rows) > limit {
		page.HasMore = true
		rows = rows[:limit]
	}
	slices.Reverse(rows)
	if page.HasMore && len(rows) > 1 && rows[0].Role == models.SoloMessageRoleAssistant {
		rows = rows[1:]
	}
	foldSavedReplies(rows)
	page.Messages = rows
	return page, nil
}

// soloMessagePageMax bounds one history page.
const soloMessagePageMax = 100

// soloLegacyEventCap is how many frames a reply kept before timelines were
// saved whole; a reply with exactly this many lost the rest.
const soloLegacyEventCap = 6000

// foldSavedReplies folds the text chunks of replies saved one frame per chunk.
func foldSavedReplies(rows []models.SoloMessage) {
	for i := range rows {
		if len(rows[i].Events) == 0 {
			continue
		}
		rows[i].EventsTruncated = len(rows[i].Events) == soloLegacyEventCap
		rows[i].Events = foldSoloEvents(rows[i].Events)
	}
}

// MessageHasAttachment checks the attachment against the specific persisted
// message in the caller's already authorized Solo session.
func (s *SoloService) MessageHasAttachment(sessionID, messageID, ref string) bool {
	var message models.SoloMessage
	if s.db.Select("images").Where("session_id = ? AND id = ?", sessionID, messageID).First(&message).Error != nil {
		return false
	}
	for _, image := range message.Images {
		if image.Ref == ref {
			return true
		}
	}
	return false
}

// PreviewMessageAttachments reads attachments explicitly submitted to the shared chat.
func (s *SoloService) PreviewMessageAttachments(sessionID, messageID string) []models.PromptImage {
	var message models.SoloMessage
	if s.db.Select("images").Where("session_id = ? AND id = ? AND preview_shared = ?", sessionID, messageID, true).First(&message).Error != nil {
		return nil
	}
	return message.Images
}

// PreviewTranscript combines saved messages with the current turn for the
// explicit main-conversation share. Callers must sanitize its event timeline.
func (s *SoloService) PreviewTranscript(id, user string) ([]models.SoloMessage, bool, error) {
	messages, err := s.Messages(id, user)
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
		messages = append(messages, models.SoloMessage{})
		copy(messages[i+2:], messages[i+1:])
		messages[i+1] = *live
		break
	}
	return messages, busy, nil
}

// PreviewLiveReply snapshots only the active turn, without reading persisted
// history. Callers must authorize the session before subscribing and sanitize
// its event timeline before sending it to public viewers.
func (s *SoloService) PreviewLiveReply(id string) (*models.SoloMessage, bool) {
	c := s.lookup(id)
	if c == nil || c.sess.Ready() {
		return nil, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.turnID == "" || c.events.Empty() {
		return nil, true
	}
	return &models.SoloMessage{ID: "live:" + c.turnID, Role: models.SoloMessageRoleAssistant, Content: c.reply.Text(), Events: c.events.Frames(), Execution: c.execution}, true
}

// PreviewPending reads the authoritative FIFO without querying stored history.
// Callers must authorize the session and redact attachments before publication.
func (s *SoloService) PreviewPending(id string) []models.SoloMessage {
	c := s.lookup(id)
	if c == nil {
		return nil
	}
	pending := c.sess.View().Pending
	out := make([]models.SoloMessage, 0, len(pending))
	for _, item := range pending {
		out = append(out, models.SoloMessage{ID: item.ID, Role: models.SoloMessageRoleUser, Content: item.Text,
			Images:      append([]models.PromptImage(nil), item.Images...),
			Annotations: append([]models.ReactAnnotation(nil), item.Annotations...)})
	}
	return out
}

// PreviewActiveTurnID reads the active FIFO item without querying history.
// Callers must authorize the preview before publishing this opaque identifier.
func (s *SoloService) PreviewActiveTurnID(id string) string {
	if c := s.lookup(id); c != nil {
		if active, ok := c.sess.Active(); ok {
			return active.ID
		}
	}
	return ""
}

// Env returns the injected env keys and their sources (never values).
func (s *SoloService) Env(id, user string) ([]SoloEnvEntry, error) {
	row, err := s.Require(id, user)
	if err != nil {
		return nil, err
	}
	out := make([]SoloEnvEntry, 0, len(row.EnvSources))
	for k, src := range row.EnvSources {
		out = append(out, SoloEnvEntry{Key: k, Source: EnvSource(src)})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Source != out[j].Source {
			return soloSourceRank(out[i].Source) < soloSourceRank(out[j].Source)
		}
		return out[i].Key < out[j].Key
	})
	return out, nil
}

func soloSourceRank(src EnvSource) int {
	switch src {
	case EnvSourceCredential:
		return 0
	case EnvSourceProject:
		return 1
	case EnvSourceAgent:
		return 2
	case EnvSourcePlatform:
		return 3
	case EnvSourceSystem:
	}
	return 4
}

// appendSystem records a platform notice in the session's language.
func (s *SoloService) appendSystem(id string, key prompts.Key, args prompts.Args) {
	msg := models.SoloMessage{ID: uuid.NewString(), SessionID: id, Role: models.SoloMessageRoleSystem, Content: prompts.Text(s.sessionLanguage(id), key, args)}
	if err := s.db.Create(&msg).Error; err != nil {
		log.Warn().Err(err).Str("session", id).Msg("solo system message persist failed")
	}
}

// applySoloResumeSnapshot attaches the session fields that KeepNone frames
// would otherwise lose when a slow subscriber is closed and the client resubscribes.
func applySoloResumeSnapshot(qs map[string]any, row *models.SoloSession) {
	if qs == nil || row == nil {
		return
	}
	qs["status"] = string(row.Status)
	qs["error"] = row.Error
	qs["sandboxId"] = row.SandboxID
	qs["currentModelId"] = row.CurrentModelID
	qs["currentConfigurationId"] = row.CurrentConfigurationID
	qs["initialConfigurationId"] = row.InitialConfigurationID
	qs["currentModelSet"] = row.CurrentModelSet
	qs["reasoningEffort"] = row.CurrentReasoningEffort
	qs["serviceTier"] = row.CurrentServiceTier
	qs["modelNotice"] = string(row.ModelNotice)
}

func (s *SoloService) publishStatus(id string) {
	row, err := s.load(id)
	if err != nil {
		return
	}
	c := s.acquire(id)
	c.stream.Session(string(SoloEventStatus), map[string]any{
		"status": string(row.Status), "error": row.Error, "sandboxId": row.SandboxID,
	}, chatsession.KeepNone)
}

// ActiveCount reports sessions with a running or queued turn (maintenance).
func (s *SoloService) ActiveCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, c := range s.chats {
		if !c.sess.Ready() {
			n++
		}
	}
	return n
}
