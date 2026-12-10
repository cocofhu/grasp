package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/clicatalog"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/workspacechanges"

	"github.com/rs/zerolog/log"
)

// errReviewUnsupported is returned (via ReactTurn.Err) when a registry-routed
// backend does not implement ReviewProvider.
var errReviewUnsupported = prompts.NewError(prompts.RuntimeReviewUnsupported, nil)

// Compile-time: the production provider must expose review capabilities so the
// engine's type-assert to ReviewProvider succeeds in real deployments.
var (
	_ ExecProvider         = (*ProviderRegistry)(nil)
	_ ReviewProvider       = (*ProviderRegistry)(nil)
	_ LiveMarkerScanner    = (*ProviderRegistry)(nil)
	_ LiveBaselinePreparer = (*ProviderRegistry)(nil)
	_ VisitorLaneProvider  = (*ProviderRegistry)(nil)
	_ SessionTurnSteerer   = (*ProviderRegistry)(nil)
)

// ProviderRegistry routes agent/react execution to the ExecProvider matching
// each agent_profile's acpBackend field.
type ProviderRegistry struct {
	providers       map[clicatalog.Backend]ExecProvider
	profilesRoot    string
	sharedAgent     func() SharedAgentView
	emit            func(runID, nodeID string, events []models.AcpEvent, busy bool)
	sandboxRegistry SandboxRegistry
}

// NewProviderRegistry builds one provider per product backend and wires a shared event sink.
func NewProviderRegistry(host *mcp.Host, opts Options) *ProviderRegistry {
	return &ProviderRegistry{
		providers:    buildAgentProviders(host, opts),
		profilesRoot: opts.ProfilesRoot,
		sharedAgent:  opts.SharedAgent,
	}
}

func (r *ProviderRegistry) Name() string { return "registry" }

// SetWorkspaceChanges binds turn capture once the feature plugins have loaded.
// Call it before any turn runs; a nil binder records no snapshots.
func (r *ProviderRegistry) SetWorkspaceChanges(bind workspacechanges.BindCapture) {
	for _, provider := range r.providers {
		if backend, ok := provider.(*acpProvider); ok {
			backend.opts.WorkspaceChanges = bind
		}
	}
}

// Start opens the process scope for polling on the registered execution providers.
func (r *ProviderRegistry) Start() {
	for _, provider := range r.providers {
		if backend, ok := provider.(*acpProvider); ok {
			backend.timeline.ticks.Start()
		}
	}
}

// Stop releases polling timers at process exit while Agent connections remain attachable.
func (r *ProviderRegistry) Stop() {
	for _, provider := range r.providers {
		if backend, ok := provider.(*acpProvider); ok {
			backend.timeline.ticks.Stop()
		}
	}
}

func (r *ProviderRegistry) PrepareLiveBaseline(ctx context.Context, runID, nodeID string) error {
	for _, p := range r.providers {
		if rp, ok := p.(ReviewProvider); ok && rp.HasLiveSession(runID, nodeID) {
			if prep, ok := p.(LiveBaselinePreparer); ok {
				return prep.PrepareLiveBaseline(ctx, runID, nodeID)
			}
			return prompts.NewError(prompts.RuntimeLiveBaselineUnsupported, nil)
		}
	}
	return errLiveSessionUnavailable
}

func (r *ProviderRegistry) LiveMarkerSIDs(ctx context.Context, runID, nodeID string) ([]string, bool, error) {
	for _, p := range r.providers {
		if scanner, ok := p.(LiveMarkerScanner); ok {
			sids, parked, err := scanner.LiveMarkerSIDs(ctx, runID, nodeID)
			if parked || err != nil {
				return sids, parked, err
			}
		}
	}
	return nil, false, nil
}

func (r *ProviderRegistry) InstallLiveGuard(ctx context.Context, runID, nodeID string, l lang.Tag) {
	for _, p := range r.providers {
		if scanner, ok := p.(LiveMarkerScanner); ok {
			scanner.InstallLiveGuard(ctx, runID, nodeID, l)
		}
	}
}

func (r *ProviderRegistry) backendFor(req NodeReq) (clicatalog.Backend, error) {
	profile := models.AgentProfile(req.Config)
	if profile == "" {
		return clicatalog.BackendUnset, prompts.NewError(prompts.RuntimeNodeUnbound, nil)
	}
	if r.profilesRoot == "" {
		return clicatalog.BackendUnset, prompts.NewError(prompts.RuntimeProfilesRootMissing, nil)
	}
	dir, err := profileDir(r.profilesRoot, profile)
	if err != nil {
		return clicatalog.BackendUnset, err
	}
	b, err := os.ReadFile(filepath.Join(dir, "agent.json"))
	if err != nil {
		return clicatalog.BackendUnset, prompts.NewError(prompts.RuntimeAgentConfigReadFailed, prompts.Args{"Agent": profile, "Detail": err})
	}
	var cfg agentFile
	if err := json.Unmarshal(b, &cfg); err != nil {
		return clicatalog.BackendUnset, prompts.NewError(prompts.RuntimeAgentConfigParseFailed, prompts.Args{"Agent": profile, "Detail": err})
	}
	if cfg.InheritModel {
		if r.sharedAgent == nil {
			return clicatalog.BackendUnset, errors.New("workspace default model is not configured")
		}
		shared := r.sharedAgent()
		if shared.ModelBinding == nil {
			return clicatalog.BackendUnset, errors.New("workspace default model is not configured")
		}
		cfg.AcpBackend = shared.AcpBackend
	}
	backend, err := ParseBackend(string(cfg.AcpBackend))
	if err != nil {
		return clicatalog.BackendUnset, fmt.Errorf("Agent %q: %w", profile, err)
	}
	return backend, nil
}

func (r *ProviderRegistry) providerFor(req NodeReq) (ExecProvider, error) {
	b, err := r.backendFor(req)
	if err != nil {
		return nil, err
	}
	p := r.providers[b]
	if p == nil {
		return nil, prompts.NewError(prompts.RuntimeBackendUnavailable, prompts.Args{"Backend": b})
	}
	return p, nil
}

// AlignChatRoute forwards a visit model switch to the backend that owns the
// parked session. Providers without the capability leave the choice untouched.
func (r *ProviderRegistry) AlignChatRoute(ctx context.Context, req NodeReq) (apperr.Code, bool, error) {
	var noNotice apperr.Code
	p, err := r.providerFor(req)
	if err != nil {
		return noNotice, false, err
	}
	aligner, ok := p.(ChatRouteAligner)
	if !ok {
		return noNotice, false, nil
	}
	return aligner.AlignChatRoute(ctx, req)
}

func (r *ProviderRegistry) RunAgent(ctx context.Context, req NodeReq) (NodeResult, error) {
	p, err := r.providerFor(req)
	if err != nil {
		return NodeResult{}, err
	}
	log.Debug().Str("run", req.RunID).Str("node", req.NodeID).
		Str("acpBackend", p.Name()).Str("bridge", AgentRuntimeLabel(clicatalog.Backend(p.Name()))).
		Msg("provider route")
	return p.RunAgent(ctx, req)
}

func (r *ProviderRegistry) ReactOpen(ctx context.Context, req NodeReq) ReactTurn {
	p, err := r.providerFor(req)
	if err != nil {
		return ReactTurn{SetupErr: err, Msg: "(" + err.Error() + ")"}
	}
	return p.ReactOpen(ctx, req)
}

// ReactResume implements ReactResumer, falling back to ReactOpen.
func (r *ProviderRegistry) ReactResume(ctx context.Context, req NodeReq, history []models.ReactMessage) ReactTurn {
	p, err := r.providerFor(req)
	if err != nil {
		return ReactTurn{SetupErr: err, Msg: "(" + err.Error() + ")"}
	}
	if rr, ok := p.(ReactResumer); ok {
		return rr.ReactResume(ctx, req, history)
	}
	return p.ReactOpen(ctx, req)
}

func (r *ProviderRegistry) ReactReply(ctx context.Context, req NodeReq, history []models.ReactMessage, human string, images []models.PromptImage, force bool) ReactTurn {
	p, err := r.providerFor(req)
	if err != nil {
		return ReactTurn{SetupErr: err, Msg: "(" + err.Error() + ")"}
	}
	return p.ReactReply(ctx, req, history, human, images, force)
}

// ReviseInPlace forwards a post-run review edit to the backend that owns the
// node's parked session (same agent_profile routing as RunAgent/ReactReply).
func (r *ProviderRegistry) ReviseInPlace(ctx context.Context, req NodeReq, history []models.ReactMessage, human string, images []models.PromptImage) ReactTurn {
	p, err := r.providerFor(req)
	if err != nil {
		return ReactTurn{Err: err}
	}
	rp, ok := p.(ReviewProvider)
	if !ok {
		return ReactTurn{Msg: "(" + prompts.Message(req.Language, errReviewUnsupported) + ")", Done: false,
			Err: errReviewUnsupported}
	}
	return rp.ReviseInPlace(ctx, req, history, human, images)
}

// CheckGit forwards the end-of-node git check to the backend that owns the
// parked session (same agent_profile routing as ReviseInPlace).
func (r *ProviderRegistry) CheckGit(ctx context.Context, req NodeReq) ReactTurn {
	p, err := r.providerFor(req)
	if err != nil {
		return ReactTurn{}
	}
	rp, ok := p.(ReviewProvider)
	if !ok {
		return ReactTurn{}
	}
	return rp.CheckGit(ctx, req)
}

// EnsureHandoff forwards the end-of-node node_complete check to the backend
// that owns the parked session (same routing as CheckGit).
func (r *ProviderRegistry) EnsureHandoff(ctx context.Context, req NodeReq) ReactTurn {
	p, err := r.providerFor(req)
	if err != nil {
		return ReactTurn{}
	}
	rp, ok := p.(ReviewProvider)
	if !ok {
		return ReactTurn{}
	}
	return rp.EnsureHandoff(ctx, req)
}

// HasLiveSession reports whether any backend holds a parked review session for
// (runID, nodeID). Sessions are parked on the backend that ran the producer, so
// we fan out like LiveNodeEvents.
func (r *ProviderRegistry) HasLiveSession(runID, nodeID string) bool {
	for _, p := range r.providers {
		if rp, ok := p.(ReviewProvider); ok && rp.HasLiveSession(runID, nodeID) {
			return true
		}
	}
	return false
}

// RetireSession closes a parked review session on every backend that holds one
// for (runID, nodeID). Idempotent no-op when none are parked.
func (r *ProviderRegistry) RetireSession(runID, nodeID string) {
	for _, p := range r.providers {
		if rp, ok := p.(ReviewProvider); ok {
			rp.RetireSession(runID, nodeID)
		}
	}
}

// CancelSessionTurn aborts an in-flight review turn on every backend that
// supports ReviewTurnCanceller (keeps the session parked).
func (r *ProviderRegistry) CancelSessionTurn(runID, nodeID string) {
	for _, p := range r.providers {
		if cp, ok := p.(ReviewTurnCanceller); ok {
			cp.CancelSessionTurn(runID, nodeID)
		}
	}
}

// SteerSessionTurn asks every backend that can steer; the one holding the
// session answers, the others report no turn.
func (r *ProviderRegistry) SteerSessionTurn(ctx context.Context, runID, nodeID, lane, text string, images []models.PromptImage) (sandbox.SteerStatus, error) {
	for _, p := range r.providers {
		sp, ok := p.(SessionTurnSteerer)
		if !ok {
			continue
		}
		if status, err := sp.SteerSessionTurn(ctx, runID, nodeID, lane, text, images); err != nil || status != sandbox.SteerNoTurn {
			return status, err
		}
	}
	return sandbox.SteerNoTurn, nil
}

// VisitorTurn runs a share-link visitor turn on the backend holding the node's
// parked session (visitor chats branch from that sandbox).
func (r *ProviderRegistry) VisitorTurn(ctx context.Context, req NodeReq, lane, prelude, human string, images []models.PromptImage, onProgress func([]models.AcpEvent, bool)) ReactTurn {
	for _, p := range r.providers {
		rp, ok := p.(ReviewProvider)
		if !ok || !rp.HasLiveSession(req.RunID, req.NodeID) {
			continue
		}
		if vp, ok := p.(VisitorLaneProvider); ok {
			return vp.VisitorTurn(ctx, req, lane, prelude, human, images, onProgress)
		}
	}
	return ReactTurn{Msg: "(" + prompts.Message(req.Language, ErrNoParkedSession) + ")", Err: ErrNoParkedSession}
}

// CancelVisitorTurn fans out to every backend; only the lane's owner acts.
func (r *ProviderRegistry) CancelVisitorTurn(runID, nodeID, lane string) {
	for _, p := range r.providers {
		if vp, ok := p.(VisitorLaneProvider); ok {
			vp.CancelVisitorTurn(runID, nodeID, lane)
		}
	}
}

// RetireVisitorLane fans out to every backend; idempotent.
func (r *ProviderRegistry) RetireVisitorLane(runID, nodeID, lane string) {
	for _, p := range r.providers {
		if vp, ok := p.(VisitorLaneProvider); ok {
			vp.RetireVisitorLane(runID, nodeID, lane)
		}
	}
}

// VisitorChatID returns the bridge chat serving a lane on whichever backend holds it.
func (r *ProviderRegistry) VisitorChatID(runID, nodeID, lane string) string {
	for _, p := range r.providers {
		if ci, ok := p.(interface {
			VisitorChatID(runID, nodeID, lane string) string
		}); ok {
			if id := ci.VisitorChatID(runID, nodeID, lane); id != "" {
				return id
			}
		}
	}
	return ""
}

// SessionBridgeState returns the first backend's bridge view for a parked
// session (sessions live on the backend that ran the producer).
func (r *ProviderRegistry) SessionBridgeState(runID, nodeID string) (BridgeStatus, bool) {
	for _, p := range r.providers {
		if bi, ok := p.(SessionBridgeInspector); ok {
			if st, hit := bi.SessionBridgeState(runID, nodeID); hit {
				return st, true
			}
		}
	}
	return BridgeStatus{}, false
}

// VisitorSessionBridgeState returns the native capability for a share-link
// visitor lane on the provider that owns it.
func (r *ProviderRegistry) VisitorSessionBridgeState(runID, nodeID, lane string) (BridgeStatus, bool) {
	for _, p := range r.providers {
		if bi, ok := p.(VisitorSessionBridgeInspector); ok {
			if st, hit := bi.VisitorSessionBridgeState(runID, nodeID, lane); hit {
				return st, true
			}
		}
	}
	return BridgeStatus{}, false
}

// AbortSessionTurn aborts the bridge turn on the backend holding the session.
func (r *ProviderRegistry) AbortSessionTurn(runID, nodeID string) bool {
	for _, p := range r.providers {
		if bi, ok := p.(SessionBridgeInspector); ok {
			if _, hit := bi.SessionBridgeState(runID, nodeID); hit {
				return bi.AbortSessionTurn(runID, nodeID)
			}
		}
	}
	return true
}

func (r *ProviderRegistry) LiveNodeEvents(ctx context.Context, runID, nodeID string) ([]models.AcpEvent, bool, error) {
	for _, p := range r.providers {
		if src, ok := p.(LiveEventSource); ok {
			ev, hit, err := src.LiveNodeEvents(ctx, runID, nodeID)
			if err != nil {
				return nil, false, err
			}
			if hit {
				return ev, true, nil
			}
		}
	}
	return nil, false, nil
}

func (r *ProviderRegistry) LiveNodeEventsPage(ctx context.Context, runID, nodeID, cursor string, limit int) ([]models.AcpEvent, string, bool, bool, error) {
	for _, p := range r.providers {
		if src, ok := p.(LiveEventPageSource); ok {
			ev, next, more, hit, err := src.LiveNodeEventsPage(ctx, runID, nodeID, cursor, limit)
			if err != nil {
				return nil, "", false, false, err
			}
			if hit {
				return ev, next, more, true, nil
			}
		}
	}
	return nil, "", false, false, nil
}

func (r *ProviderRegistry) AbortRun(runID string) {
	for _, p := range r.providers {
		if ab, ok := p.(RunAborter); ok {
			ab.AbortRun(runID)
		}
	}
}

func (r *ProviderRegistry) SetEventSink(fn func(runID, nodeID string, events []models.AcpEvent, busy bool)) {
	r.emit = fn
	for _, p := range r.providers {
		if sink, ok := p.(interface {
			SetEventSink(func(runID, nodeID string, events []models.AcpEvent, busy bool))
		}); ok {
			sink.SetEventSink(fn)
		}
	}
}

func (r *ProviderRegistry) SetBridgeLiveSink(fn func(runID, nodeID, lane string)) {
	for _, p := range r.providers {
		if sink, ok := p.(interface {
			SetBridgeLiveSink(func(runID, nodeID, lane string))
		}); ok {
			sink.SetBridgeLiveSink(fn)
		}
	}
}

func (r *ProviderRegistry) SetSandboxRegistry(reg SandboxRegistry) {
	r.sandboxRegistry = reg
	for _, p := range r.providers {
		if sr, ok := p.(SandboxRegistrar); ok {
			sr.SetSandboxRegistry(reg)
		}
	}
}

// ArchiveRunSandboxLogs forwards to the shared sandbox registry when it
// implements RunSandboxLogArchiver (production SandboxService).
func (r *ProviderRegistry) ArchiveRunSandboxLogs(ctx context.Context, runID string) (int, prompts.Key) {
	for _, p := range r.providers {
		if a, ok := p.(RunSandboxLogArchiver); ok {
			return a.ArchiveRunSandboxLogs(ctx, runID)
		}
	}
	return 0, prompts.RunFailureLogNoService
}

// CancelRunResources forwards deletion intent to each backend registry. Calls
// are idempotent because multiple coding tools can share one physical sandbox.
func (r *ProviderRegistry) CancelRunResources(ctx context.Context, runID string) error {
	if cleanup, ok := r.sandboxRegistry.(interface {
		CancelRunSandboxes(context.Context, string) error
	}); ok {
		return cleanup.CancelRunSandboxes(ctx, runID)
	}
	var failures []error
	for _, p := range r.providers {
		if cleanup, ok := p.(RunResourceCanceller); ok {
			if err := cleanup.CancelRunResources(ctx, runID); err != nil {
				failures = append(failures, err)
			}
		}
	}
	return errors.Join(failures...)
}
