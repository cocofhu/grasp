package session

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/cocofhu/grasp/plugins/agent-loop/execution/selection"
	grantsapi "github.com/cocofhu/grasp/plugins/agent/api/grants"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	workspaceapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/workspace"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
)

// ConversationSandboxInfo is the sandbox state shown on a session.
type ConversationSandboxInfo struct {
	KeepAlive       bool                       `json:"keepAlive"`
	ID              uint                       `json:"id"`
	Name            string                     `json:"name"`
	Status          sandboxstate.SandboxStatus `json:"status"`
	ContainerStatus string                     `json:"containerStatus,omitempty"`
	Connected       bool                       `json:"connected"`
	HasCodeServer   bool                       `json:"hasCodeServer"`
	// Paused is set on live views of a running session whose provider
	// sandbox is exited/stopped without a user stop.
	Paused    bool   `json:"paused,omitempty"`
	Error     string `json:"error,omitempty"`
	CreatedAt string `json:"createdAt,omitempty"`
	// RecoveryKind is "snapshot" (E2B, idle-reclaimed) or "files" (Docker/K8s).
	RecoveryKind sandboxstate.SandboxRecoveryKind `json:"recoveryKind,omitempty"`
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
	Busy             bool                         `json:"busy"`
	Waiting          int                          `json:"waiting"`
	Sandbox          *ConversationSandboxInfo     `json:"sandbox,omitempty"`
	Capabilities     *grantsapi.AgentCapabilities `json:"capabilities,omitempty"`
	ReasoningEfforts []string                     `json:"reasoningEfforts"`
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

func (s *Service) agentMeta(name string) (backend clicatalog.Backend, model string) {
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

func (s *Service) populateAgentView(ctx context.Context, v *ConversationView, live bool) {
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

	selected, err := s.selection.Agent(row)
	if err != nil {
		v.Backend, v.Model = clicatalog.BackendUnset, ""
		return
	}
	v.Backend = selected.AcpBackend
	if cfg, err := s.selection.Catalog.Configuration(selected.ModelBinding.ConfigurationID); err == nil {
		v.Model = cfg.Binding.ModelID
	}
	model := selection.ModelID(row)
	if choices := s.selection.ReasoningEfforts(selected, model); choices != nil {
		v.ReasoningEfforts = choices
	}
	if live {
		if choices := s.selection.LiveReasoningEfforts(ctx, row, selected, model); choices != nil {
			v.ReasoningEfforts = choices
		}
	}
	if def := s.selection.ToolDefaultEffort(selected, model); slices.Contains(v.ReasoningEfforts, def) {
		v.DefaultReasoningEffort = def
	}
}

// conversationLiveViewBudget bounds every guest probe behind one session detail read.
// A busy or unreachable sandbox must not hold the saved session and history
// hostage: once it is spent the view keeps the persisted values and reports
// the container status as unknown.
var conversationLiveViewBudget = 3 * time.Second

func (s *Service) view(ctx context.Context, row *conversationapi.Session, live bool, depth turnqueue.Depth) ConversationView {
	if live {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, conversationLiveViewBudget)
		defer cancel()
	}
	v := ConversationView{Session: *row, ReasoningEfforts: []string{}, ServiceTiers: s.selection.ServiceTiers(row)}
	s.populateAgentView(ctx, &v, live)
	v.Busy, v.Waiting = depth.Busy, depth.Waiting
	if s.sbx == nil || row.WorkspaceDeleted {
		return v
	}
	v.WorkDir = workspaceapi.GuestDir(s.sbx.WorkspaceDir(), row.WorkDir)
	var record *sandboxrecord.Resident
	if row.SandboxID != 0 {
		v.Steerable = s.steerable(row.ID)
		var err error
		record, err = s.sbx.Get(row.SandboxID)
		if err != nil {
			return v
		}
	}
	kind := s.sbx.RecoveryKindForView(record)
	if kind != sandboxstate.SandboxRecoveryKindUnset {
		exempt := kind == sandboxstate.SandboxRecoveryKindFiles
		v.IdleReclaimExempt = &exempt
	}
	if record == nil {
		return v
	}
	if point, ok := record.LatestRecoveryPoint(); ok {
		v.BackupSize, v.BackupAt = point.Size, &point.CreatedAt
	}
	summary := &ConversationSandboxInfo{
		KeepAlive: record.KeepAlive,
		ID:        record.ID, Name: record.Name, Status: record.Status, Error: record.Error,
		HasCodeServer: record.SupportsIDE, CreatedAt: record.CreatedAt.Format(time.RFC3339),
		RecoveryKind: kind, ModelActiveAt: record.ModelActiveAt, ExternalSessions: max(s.sbx.ExternalSessions(record.ID), record.WorkspaceLeases.ExternalCount(time.Now())),
	}
	if live {
		if liveView, err := s.sbx.GetView(ctx, record.ID); err == nil && liveView != nil {
			summary.Status = liveView.Status
			summary.ContainerStatus = string(liveView.ContainerStatus)
			summary.Connected = liveView.Connected
			summary.HasCodeServer = liveView.HasCodeServer
			summary.DestroyAt = liveView.DestroyAt
			summary.Paused = row.Status == sessionstate.Running &&
				(liveView.ContainerStatus == sandboxstate.SandboxObservationExited || liveView.ContainerStatus == sandboxstate.SandboxObservationStopped)
		}
	}
	v.Sandbox = summary
	return v
}

// List returns the user's sessions, newest activity first. status filters
// to "active" (starting/running) when set.
func (s *Service) List(ctx context.Context, user, status string) ([]ConversationView, error) {
	rows, err := s.visibleSessions(ctx, user, status == ConversationListFilterActive)
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(rows))
	for i := range rows {
		ids[i] = rows[i].ID
	}
	depths, err := s.runtime.PendingStore().Depths(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]ConversationView, 0, len(rows))
	for i := range rows {
		out = append(out, s.view(ctx, &rows[i], false, depths[rows[i].ID]))
	}
	return out, nil
}

// Get returns one session with live sandbox state, bounded by
// conversationLiveViewBudget.
func (s *Service) Get(ctx context.Context, id, user string) (*ConversationView, error) {
	row, err := s.Require(id, user)
	if err != nil {
		return nil, err
	}
	depths, err := s.runtime.PendingStore().Depths(ctx, []string{id})
	if err != nil {
		return nil, err
	}
	v := s.view(ctx, row, true, depths[id])
	return &v, nil
}
