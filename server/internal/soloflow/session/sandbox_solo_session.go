package session

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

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
	projectapi "github.com/cocofhu/grasp/internal/project/api"
	refapi "github.com/cocofhu/grasp/internal/reference/api"
	runmodule "github.com/cocofhu/grasp/internal/run"
	sandboxrecord "github.com/cocofhu/grasp/internal/sandbox/record"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/solo/workspaceowner"
	"github.com/cocofhu/grasp/internal/soloflow"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
	"gorm.io/gorm"
)

const (
	// soloPrepareTimeout bounds waiting for a cold sandbox (image pull + clone).
	soloPrepareTimeout = 20 * time.Minute
	soloWakeAttempts   = 3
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

// SoloService runs Solo sessions: one Agent, an optional project, a resident
// sandbox and a FIFO of chat turns per session.
type SoloService struct {
	soloRows
	blobs blob.Store

	sbx      SoloResidents
	agents   soloAgentCatalog
	projects projectapi.Repositories
	chat     soloChatter
	// modelAlign overrides the sandbox when tests need to record or fail a
	// switch without calling the bridge. Nil uses the sandbox service.
	modelAlign    soloModelAligner
	runtime       *soloflow.Runtime[soloChat]
	workflowTurns *chatsession.WorkflowTurns
	workflowLocks [64]sync.Mutex
	workflowTools WorkflowTools
	// failedRestarts retains only failed status writes until recovery or a user retry.
	failedRestarts  sync.Map // restartAttempt -> failure text
	retryReferences atomic.Bool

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
func NewSoloService(db *gorm.DB, sbx SoloResidents, agents soloAgentCatalog, projects projectapi.Repositories) *SoloService {
	s := &SoloService{
		soloRows: newSoloRows(db), sbx: sbx, agents: agents, projects: projects,
		pausedSandboxes: map[uint]bool{},
		workflowTurns:   chatsession.NewWorkflowTurns(db).WithRunFilter(runmodule.DispatchableRuns),
	}
	s.runtime = s.newSoloRuntime()
	if sbx != nil {
		s.chat = sbx
		sbx.SetSoloSandboxDestroyHook(s.onSandboxGone)
		sbx.SetSoloSandboxRecoveredHook(s.onSandboxRecovered)
		sbx.SetSoloResumeFailedHook(s.publishStatus)
		sbx.SetSoloSandboxPausedHook(s.onSandboxPaused)
		sbx.SetSoloBusyLookup(func(id uint) bool {
			row, err := s.SessionForResident(id)
			if err != nil {
				return false
			}
			if c := s.lookup(row.ID); c != nil {
				sn := c.sess.Snapshot()
				if sn.Busy || sn.Waiting > 0 {
					return true
				}
			}
			return s.runtime.Deferred(row.ID)
		})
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

// Projects returns the repository catalog used by Solo.
func (s *SoloService) Projects() projectapi.Repositories { return s.projects }

// ActiveProjectSessionCount counts active Solo sessions with this repository.
func (s *SoloService) ActiveProjectSessionCount(id string) int {
	active, _ := workspaceowner.ActiveProjectSessions(s.db, id)
	return len(active)
}

// ResourceSandbox resolves the current artifact namespace of an owned session.
func (s *SoloService) ResourceSandbox(id, user string) (models.Sandbox, error) {
	var sb models.Sandbox
	row, err := s.Require(id, user)
	if err != nil || row.SandboxID == 0 {
		return sb, err
	}
	resident, err := s.residentRecords.SoloResidentResource(row.SandboxID, row.ID)
	sb = models.Sandbox(resident)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return sb, nil
	}
	return sb, err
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
				agent = s.sbx.EffectiveAgent(agent)
			}
			v.Skills = soloSkills(agent.Files)
			if selected, err := s.sessionAgent(row); err == nil {
				agent = selected
				v.Backend = selected.AcpBackend
				if cfg, err := modelconfig.NewConfigurations(s.db).Get(selected.ModelBinding.ConfigurationID); err == nil {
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
				v.Backend, v.Model = modelrouting.BackendUnset, ""
			}
		}
	}
	if c := s.lookup(row.ID); c != nil {
		sn := c.sess.Snapshot()
		v.Busy, v.Waiting = sn.Busy, sn.Waiting
	}
	if s.sbx == nil {
		return v
	}
	var sb *sandboxrecord.Resident
	if row.SandboxID != 0 {
		v.Steerable = s.sbx.SupportsSteer(row.SandboxID)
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
	v.ArtifactRunID = sb.RunID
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
	if strings.TrimSpace(string(s.sbx.EffectiveAgent(agent).AcpBackend)) == "" {
		return nil, soloErrParams(http.StatusBadRequest, apperr.AgentNoBackend, "agent %q has no coding CLI configured",
			map[string]any{"agent": agentName}, agentName)
	}
	snaps, err := s.projects.Snapshot(in.Repos)
	if err != nil {
		return nil, err
	}
	row, err := s.openingSession(user, in, agent, snaps)
	if err != nil {
		return nil, err
	}
	first := &soloTurn{Text: in.Text, Images: in.Images}
	if err := s.prepareSoloCommand(agentName, first, len(in.References) > 0); err != nil {
		return nil, err
	}
	// Checked before anything is created so a bad pick costs no sandbox.
	references, err := s.prepareReferences(ctx, row, in.References)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(in.Title) == "" && strings.TrimSpace(in.Text) == "" && len(references) > 0 {
		row.Title = truncRunes("@"+references[0].Title, 30)
	}
	if err := s.CreateSession(row); err != nil {
		return nil, err
	}
	if err := s.openSandbox(ctx, row); err != nil {
		s.RemoveFailedStart(row)
		var lim sandboxops.ErrSandboxLimit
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
		if _, err := s.runtime.Enqueue(row.ID, first); err != nil {
			log.Warn().Err(err).Str("session", row.ID).Msg("solo first message enqueue failed")
		}
	}
	return s.Get(ctx, row.ID, user)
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

	// Keep the opening callback's timestamp at the database's precision.
	now := time.Now().Truncate(time.Millisecond)
	return &models.SoloSession{
		ID: uuid.NewString(), UserID: user, Title: soloTitle(in, agentName), AgentName: agentName,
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
	row, err := s.Require(id, user)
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
	row, err := s.Require(id, user)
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
	if err := s.releaseInactive(ctx, row); err != nil {
		return err
	}
	if err := s.deleteSessionRows(ctx, row); err != nil {
		return err
	}
	s.runtime.Forget(row.ID)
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
