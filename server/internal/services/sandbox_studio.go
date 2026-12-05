package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/internal/envauth"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	"github.com/cocofhu/grasp/internal/runtime"
	"github.com/cocofhu/grasp/internal/sandbox"
	"github.com/rs/zerolog/log"
)

func firstRepoURL(repos []models.SessionRepo) string {
	if len(repos) == 0 {
		return ""
	}
	return repos[0].RepoURL
}

// restartSoloAgent drops the native conversation inside the running sandbox.
// The recovery lock and busy flag serialize it with chat, recovery and model switches.
func (s *SandboxService) restartSoloAgent(ctx context.Context, id uint) error {
	unlock, err := s.lockSoloRecovery(ctx, id)
	if err != nil {
		return err
	}
	ls, _, err := s.ensureConnected(ctx, id)
	if err != nil {
		unlock()
		return err
	}
	s.mu.Lock()
	if ls.busy || ls.switching {
		s.mu.Unlock()
		unlock()
		return fmt.Errorf("sandbox busy")
	}
	ls.busy = true
	s.mu.Unlock()
	unlock()
	defer func() {
		s.mu.Lock()
		ls.busy = false
		s.mu.Unlock()
	}()
	return ls.acp.RestartChatContext(ctx)
}

// ChatWithTimeout is Chat with an optional total time limit. timeout<=0 sets
// none: an active turn may run as long as it needs, and a stalled one ends on
// the sandbox no-activity watchdog or ctx cancellation. execution is the turn's
// route as its reply shows it; usage reported without a model is recorded
// under its model. nil keeps the connection's.
//
// Returns the turn's TokenUsage (+ optional by-model breakdown) from
// prompt_done (nil = not reported), including failed turns. Provider failures
// are errors even when their transport completed with prompt_done.
func (s *SandboxService) ChatWithTimeout(ctx context.Context, id uint, text string, images []models.PromptImage, timeout time.Duration, execution *models.ChatExecution, onEvent func(json.RawMessage)) (*models.TokenUsage, models.TokenUsageByModel, error) {
	unlock, err := s.lockSoloRecovery(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	if _, _, err := s.ensureRunningLocked(ctx, id); err != nil {
		sandbox.ReportDiagnosticStage(ctx, "agent.sandbox_unavailable", "")
		unlock()
		return nil, nil, err
	}
	sandbox.ReportDiagnosticStage(ctx, "agent.sandbox_ready", "")
	ls, row, err := s.ensureConnected(ctx, id)
	if err != nil {
		sandbox.ReportDiagnosticStage(ctx, "agent.connect_failed", "")
		unlock()
		return nil, nil, err
	}
	sandbox.ReportDiagnosticStage(ctx, "agent.connected", "")
	s.mu.Lock()
	if ls.busy || ls.switching {
		s.mu.Unlock()
		unlock()
		sandbox.ReportDiagnosticStage(ctx, "agent.busy", "")
		return nil, nil, fmt.Errorf("sandbox busy")
	}
	ls.busy = true
	s.mu.Unlock()
	unlock()
	// Suspend TTL while the turn runs.
	defer func() {
		s.mu.Lock()
		ls.busy = false
		s.mu.Unlock()
		s.MarkModelActivity(id)
	}()

	chatCtx, cancel := context.WithCancel(ctx)
	if timeout > 0 {
		chatCtx, cancel = context.WithTimeout(ctx, timeout)
	}
	defer cancel()
	result, err := s.codexLiveTurn(chatCtx, id, func() (*sandbox.ChatResult, error) {
		result, err := ls.acp.WithExecution(execution).ChatStream(chatCtx, text, images, onEvent)
		recordTurnUsage(s.db, sandboxChatUsage(row), result, err)
		return result, err
	})
	if result == nil {
		return nil, nil, err
	}
	if result.SessionReset {
		log.Warn().Uint("sandbox", id).Msg("coding agent replaced its native session; next Solo turn carries dialogue context")
		s.db.Model(&models.SoloSession{}).Where("sandbox_id = ?", id).Update("session_context_pending", true)
	}
	// A partial reply is not a completed turn. ChatStream preserves it with a
	// nil error for callers that inspect Interrupted; this usage-only API must
	// surface an unexpected interruption before discarding that flag. Explicit
	// cancellation and terminal timeout outcomes retain their existing handling.
	if err == nil && result.Interrupted && result.StopReason == "" && chatCtx.Err() == nil {
		var closed error
		if !ls.acp.IsConnected() {
			closed = sandbox.ErrConnClosed
		}
		if failure := strings.TrimSpace(result.ErrorText); failure == "" {
			err = prompts.NewError(prompts.StatusTurnInterrupted, prompts.Args{"Cause": closed})
		} else if closed != nil {
			err = fmt.Errorf("%w: %s", closed, failure)
		} else {
			err = errors.New(failure)
		}
	}
	// ChatStream keeps provider failures in the result for callers such as
	// React that render partial output themselves. This API only returns usage,
	// so preserve the failure before discarding the rest of that result. Keep
	// existing transport errors and partial timeout/cancel outcomes unchanged.
	if err == nil && (result.Failed || !result.Interrupted && strings.TrimSpace(result.ErrorText) != "") {
		switch failure := strings.TrimSpace(result.ErrorText); {
		case failure != "":
			err = errors.New(failure)
		case result.StopReason == "refusal":
			err = prompts.NewError(prompts.StatusTurnRefused, nil)
		default:
			err = prompts.NewError(prompts.StatusTurnFailed, nil)
		}
	}
	return models.CloneTokenUsage(result.Usage), models.CloneTokenUsageByModel(result.UsageByModel), err
}
func (s *SandboxService) Cancel(id uint) {
	s.mu.Lock()
	ls := s.live[id]
	switching := ls != nil && ls.switching
	s.mu.Unlock()
	if switching {
		return
	}
	if ls != nil && ls.acp != nil {
		_ = ls.acp.Cancel()
	}
}

// ensureConnected returns the live connection of a Solo sandbox, re-establishing
// it lazily if the process restarted while the container kept running.
func (s *SandboxService) ensureConnected(ctx context.Context, id uint) (*liveSandbox, *models.Sandbox, error) {
	var row models.Sandbox
	if err := s.db.First(&row, id).Error; err != nil {
		return nil, nil, fmt.Errorf("sandbox not found")
	}
	if row.Purpose != SandboxPurposeSolo {
		return nil, nil, fmt.Errorf("sandbox %d is not a Solo sandbox", id)
	}
	s.mu.Lock()
	ls := s.live[id]
	switching := ls != nil && ls.switching
	s.mu.Unlock()
	if switching {
		return nil, nil, errSandboxSwitching
	}
	agent, _ := s.skills.Get(row.Profile)
	effective, err := s.appliedSoloAgent(&row, ls, s.effectiveAgent(agent))
	if err != nil {
		return nil, nil, err
	}
	bindings, err := s.currentSandboxBindings(effective, row.Repos)
	if err != nil {
		return nil, nil, err
	}
	s.mu.Lock()
	err = checkAppliedBindings(bindings, &row, ls)
	s.mu.Unlock()
	if err != nil {
		return nil, nil, err
	}
	agent = effective
	if ls != nil && ls.acp != nil && ls.acp.IsConnected() {
		return ls, &row, nil
	}
	if s.mgr.Status(ctx, row.Name) != "running" {
		return nil, nil, errSandboxNotRunning(row.Status)
	}
	sb, err := s.mgr.Attach(ctx, row.Name)
	if err != nil {
		return nil, nil, fmt.Errorf("attach: %w", err)
	}
	// Attach rebuilds the handle from the gateway record, which carries no env;
	// restore the acp-bridge secret so ACP() can log in before dialing /ws.
	sb.Password = row.Token
	// The gateway retains the original workspace even if the Agent's current
	// default layout changed while it was asleep.
	if agent.Layout.ConfigRoot != "" {
		sb.ConfigRoot = agent.Layout.ConfigRoot
	}
	mcpVars := runtime.MergeEnvIntoTemplateVars(nil, envauth.StripSecretEnvKeys(agent.Env))
	if s.credentialReferences != nil {
		mcpVars = runtime.MergeEnvIntoTemplateVars(s.credentialReferences(), mcpVars)
	}
	specs := filterAgentPlatformMCP(resolveAgentMCP(agent.MCP, mcpVars))
	specs = append(specs, s.soloPlatformSpecs(&row)...)
	language := s.soloLanguage(&row)
	// Rebuild + SSH-sync ConfigHome so remote pods missing mcp.json/rules
	// (hostPath ignored by K8s gateway) heal on reconnect.
	if s.mgr != nil {
		deepSeekHarness := runtime.NormalizeBackend(agent.AcpBackend) == runtime.BackendDeepSeekHarness
		sharedWorkDir := ""
		if deepSeekHarness && s.shared != nil {
			sharedWorkDir = s.shared.WorkDir()
		}
		if home, err := sandbox.BuildConfigHome(sandbox.ConfigHomeSpec{
			BaseWorkDirSrc:   sharedWorkDir,
			WorkDirSrc:       s.skills.WorkDir(row.Profile),
			Language:         language,
			DeepSeekHarness:  deepSeekHarness,
			IncludeGraspTool: hasGraspToolSpec(specs),
			MCP:              specs,
			OpenCode:         runtime.NormalizeBackend(agent.AcpBackend) == runtime.BackendOpenCode,
			Codex:            runtime.NormalizeBackend(agent.AcpBackend) == runtime.BackendCodex,
		}); err != nil {
			if deepSeekHarness {
				return nil, nil, fmt.Errorf("reconnect: rebuild DeepSeek Harness config home: %w", err)
			}
			log.Warn().Err(err).Uint("sandbox", id).Msg("reconnect: rebuild config home failed")
		} else {
			s.mgr.EnsureConfigHome(ctx, sb, home, sb.ConfigRoot)
			_ = os.RemoveAll(home)
		}
		// Re-seed helpers on reconnect so SPA mcp_advertise proxies /
		// artifact-upload land after control-plane upgrades. Idempotent.
		s.mgr.EnsureHelpers(ctx, sb)
	}
	acp := sb.ACP(language).
		WithSession(sb.WorkspaceDir, runtime.MCPServersJSON(specs)).
		WithBridgeModel(agent.Env["ACP_BRIDGE_MODEL"])
	if err := acp.Connect(ctx); err != nil {
		acp.Close()
		return nil, nil, fmt.Errorf("reconnect acp: %w", err)
	}
	var prepared *preparedAgentContainer
	home := ""
	if ls != nil {
		prepared, home = ls.prepared, ls.home
	}
	ls = &liveSandbox{
		sb: sb, acp: acp, prepared: prepared, home: home,
		soloRouteAgent:          &agent,
		modelBindingFingerprint: bindings.model,
		gitBindingsFingerprint:  bindings.git,
	}
	s.mu.Lock()
	s.live[id] = ls
	s.mu.Unlock()
	if !s.codexLogins.Registered(liveCodexKey(id)) {
		backend := runtime.NormalizeBackend(agent.AcpBackend)
		credentialID := runtime.CodexLoginCredentialForBinding(backend, agent.ModelBinding, s.modelBinding)
		s.registerLiveCodex(id, sb, credentialID, codexLiveAuthPath(backend, agent.Layout.ConfigRoot), "")
	} else {
		s.codexLogins.Bind(liveCodexKey(id), sb)
	}
	return ls, &row, nil
}

// Stop uses the same save-before-release transition as automatic idle recovery.
func (s *SandboxService) Stop(ctx context.Context, id uint) error {
	return s.Reclaim(ctx, id)
}

// Destroy removes the workload and every recovery point. Failed cleanup keeps
// a durable row so the sweeper can retry instead of silently leaking storage.
func (s *SandboxService) Destroy(ctx context.Context, id uint) error {
	unlock, err := s.lockSoloRecovery(ctx, id)
	if err != nil {
		return err
	}
	defer unlock()
	row, err := s.Get(id)
	if err != nil {
		return err
	}
	if s.isBusyRow(row) {
		return prompts.APIError(http.StatusConflict, prompts.ErrorsSandboxDestroyBusy, nil)
	}
	s.traceSoloSandbox(ctx, row, "sandbox.destroy_started", "deleting")
	if row.Purpose == SandboxPurposeSolo {
		s.mu.Lock()
		live := s.live[id]
		var guest *sandbox.Sandbox
		if live != nil {
			guest = live.sb
		}
		s.mu.Unlock()
		s.archiveSoloDiagnostics(ctx, row, guest, true)
	}
	s.archiveWorkspaceChanges(ctx, row, nil)
	if err := s.db.Model(&models.Sandbox{}).Where("id = ?", id).Updates(map[string]any{"cleanup_pending": true, "status": "deleting"}).Error; err != nil {
		return err
	}
	s.teardownLive(id)
	if row.Purpose != SandboxPurposeSolo {
		s.archiveLog(ctx, row.Name)
	}
	if err := s.mgr.DestroyByName(ctx, row.Name); err != nil {
		s.traceSoloSandbox(ctx, row, "sandbox.destroy_failed", "failed")
		s.scheduleDiagnostic(row.ID)
		status, probeErr := s.mgr.ProbeStatus(ctx, row.Name)
		released := probeErr == nil && workloadReleasedStatus(status)
		return s.cleanupFailure(id, err, released)
	}
	// The gateway has completed provider API deletion, not necessarily physical
	// host garbage collection. Local/archive cleanup may still fail; keep its
	// retry row without occupying a released compute slot.
	if err := s.db.Model(&models.Sandbox{}).Where("id = ?", id).Update("status", "stopped").Error; err != nil {
		return err
	}
	if err := s.pruneRecoveryPoints(ctx, row, 0); err != nil {
		return s.cleanupFailure(id, err, true)
	}
	if row.HomeDir != "" {
		if err := os.RemoveAll(row.HomeDir); err != nil {
			return s.cleanupFailure(id, err, true)
		}
	}
	if row.Purpose == SandboxPurposeSolo {
		defer s.invokeSoloDestroyHook(row.ID)
	}
	if err := s.db.Delete(&models.Sandbox{}, id).Error; err != nil {
		return err
	}
	s.traceSoloSandbox(ctx, row, "sandbox.destroyed", "deleted")
	s.finishDiagnosticInstance(ctx, row)
	s.forgetModelActivity(id)
	s.releaseSandboxScope(row.Purpose, row.RunID, "sandbox_destroyed")
	return nil
}

func (s *SandboxService) cleanupFailure(id uint, err error, workloadReleased bool) error {
	updates := map[string]any{"error": failureText(s.Language(id), prompts.NewError(prompts.StatusCleanupPending, prompts.Args{"Detail": err}))}
	if workloadReleased {
		updates["status"] = "stopped"
	}
	return errors.Join(err, s.db.Model(&models.Sandbox{}).Where("id = ?", id).Updates(updates).Error)
}

// releaseSandboxScope frees the host's in-memory state for a namespace a Solo
// sandbox owns once its row is gone. Workflow run namespaces belong to the
// engine and are never released here.
func (s *SandboxService) releaseSandboxScope(purpose, runID, reason string) {
	if s.host == nil || runID == "" || purpose != SandboxPurposeSolo {
		return
	}
	s.host.ReleaseRun(runID, reason)
}

// CleanupIdle saves and releases all currently idle environments.
func (s *SandboxService) CleanupIdle(ctx context.Context) (destroyed, skipped int) {
	var rows []models.Sandbox
	if s.db.Where("status = ?", "running").Find(&rows).Error != nil {
		return 0, 0
	}
	for _, row := range rows {
		if err := s.Reclaim(ctx, row.ID); err != nil {
			skipped++
		} else {
			destroyed++
		}
	}
	return destroyed, skipped
}

// RunSweeper saves idle environments and retries authorized cleanup.
func (s *SandboxService) RunSweeper(ctx context.Context) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.sweepOnce(ctx)
		}
	}
}

func (s *SandboxService) sweepOnce(ctx context.Context) {
	s.RetryRecoveryCleanup(ctx)
	var rows []models.Sandbox
	if s.db.Where("status = ? AND cleanup_pending = ?", "running", false).Find(&rows).Error == nil {
		s.sweepRows(ctx, rows)
	}
}

func (s *SandboxService) sweepRows(ctx context.Context, rows []models.Sandbox) {
	for _, row := range rows {
		if ctx.Err() != nil {
			return
		}
		now := time.Now()
		exempt := s.idleReclaimExempt(ctx, &row)
		if s.modelBusy(&row) {
			// Long turns keep the persisted interval fresh across restarts.
			if now.Sub(s.modelIdleSince(&row)) >= time.Minute {
				s.MarkModelActivity(row.ID)
			}
			continue
		}
		if s.externalBusy(row.ID) {
			continue
		}
		if exempt || !s.idleDue(&row, now) || s.keepAlive(&row) {
			s.maybeTrimMemory(ctx, row, now)
			continue
		}
		unlock, err := s.lockSoloRecovery(ctx, row.ID)
		if err != nil {
			return
		}
		err = s.reclaimLocked(ctx, row.ID, true)
		unlock()
		if err != nil {
			log.Debug().Err(err).Str("name", row.Name).Msg("idle save deferred")
		}
	}
}

// ReconcileOnStartup syncs DB rows with live gateway state after a restart and
// drops orphan managed sandboxes not tracked in the DB. Dropping a local row
// always Destroy()s the gateway instance first so sandbox_gateway.sandboxes
// (and the workload it protects) cannot outlive the platform list.
//
// adopted names run sandboxes the engine will reattach: they stay in use with
// no destroy deadline. Run sandboxes are never Attach()ed here, because Attach
// pushes a newer runtime bundle and restarts an idle bridge, which would drop
// the agent session the engine is about to reconnect to.
func (s *SandboxService) ReconcileOnStartup(ctx context.Context, adopted map[string]bool) {
	var rows []models.Sandbox
	if err := s.db.Find(&rows).Error; err != nil {
		return
	}
	// tracked = gateway ids / names that must survive the orphan pass.
	// Only rows we keep are recorded — recycled names must not block Destroy.
	tracked := map[string]bool{}
	// protectedCorr = Names of kept Solo rows, which may still be placeholders;
	// orphan pass skips gateway sandboxes labeled grasp.name=<placeholder>.
	protectedCorr := map[string]bool{}
	for i := range rows {
		row := &rows[i]
		// Only workflow runs and Solo sessions own sandboxes; any other row has
		// no owner left to resume or release it.
		if row.Purpose != "run" && row.Purpose != SandboxPurposeSolo {
			s.destroyLocalSandbox(ctx, row)
			continue
		}
		if row.CleanupPending || row.RecoveryKind != "" || len(row.RecoveryPoints) > 0 || row.Status == "stopped" || row.Status == "saving" || row.Status == "resuming" {
			tracked[row.Name] = true
			continue
		}
		if row.Purpose == "run" {
			s.reconcileRunSandbox(ctx, row, adopted[row.Name], tracked)
			continue
		}
		s.reconcileSoloSandbox(ctx, row, tracked, protectedCorr)
	}
	// Recycle managed gateway sandboxes with no surviving local Name (g1.3).
	managed, err := s.mgr.ListManaged(ctx)
	if err != nil {
		return
	}
	corrKey := sandbox.CorrelationNameKey()
	for i := range managed {
		sb := &managed[i]
		if tracked[sb.ID] {
			continue
		}
		if corr := sb.Labels[corrKey]; corr != "" && protectedCorr[corr] {
			continue
		}
		_ = s.mgr.DestroyByName(ctx, sb.ID)
		log.Info().Str("name", sb.ID).Msg("destroyed orphan sandbox container")
	}
}

// reconcileRunSandbox keeps a live per-run node sandbox across a restart. An
// adopted one is marked in use for the reattaching driver; other live rows
// start the shared idle interval. Missing rows remain available for diagnosis.
func (s *SandboxService) reconcileRunSandbox(ctx context.Context, row *models.Sandbox, adopted bool, tracked map[string]bool) {
	status, err := s.mgr.ProbeStatus(ctx, row.Name)
	if sandbox.GatewayRecordMissing(err) {
		status, err = "not_found", nil
	}
	if err != nil {
		tracked[row.Name] = true
		log.Warn().Err(err).Str("name", row.Name).Msg("run sandbox status unavailable; retaining sandbox")
		return
	}
	if status != "running" {
		tracked[row.Name] = true
		return
	}
	tracked[row.Name] = true
	if adopted {
		s.mu.Lock()
		s.runActive[row.Name] = true
		s.mu.Unlock()
		return
	}
	// The persisted model interval continues; a restart is not model activity.
	s.archiveLog(ctx, row.Name)
}

// destroyLocalSandbox tears down the gateway instance (by Name and by
// grasp.name correlation) then deletes the local list row.
func (s *SandboxService) destroyLocalSandbox(ctx context.Context, row *models.Sandbox) {
	if err := s.CancelSandbox(ctx, row.ID); err != nil {
		log.Warn().Err(err).Str("name", row.Name).Msg("sandbox cleanup retained for retry")
	}
}

func (s *SandboxService) isBusyRow(row *models.Sandbox) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ls := s.live[row.ID]; ls != nil && (ls.busy || ls.switching) {
		return true
	}
	return row.Purpose == "run" && (s.runActive[row.Name] || s.runTasks[row.Name] > 0)
}

func (s *SandboxService) teardownLive(id uint) {
	s.mu.Lock()
	ls := s.live[id]
	delete(s.live, id)
	s.mu.Unlock()
	s.codexLogins.Unregister(liveCodexKey(id))
	if ls != nil && ls.acp != nil {
		ls.acp.Close()
	}
}

// truncErr renders an error to a bounded string for persistence/display.
func truncErr(err error) string {
	if err == nil {
		return ""
	}
	s := err.Error()
	if len(s) > 500 {
		s = s[:500]
	}
	return s
}

// resolveAgentMCP maps an Agent's MCP entries to sandbox specs, substituting
// run-scoped template vars and dropping entries that resolve to empty.
func resolveAgentMCP(in []MCPServer, vars map[string]string) []sandbox.MCPServerSpec {
	if len(in) == 0 {
		return nil
	}
	out := make([]sandbox.MCPServerSpec, 0, len(in))
	for _, m := range in {
		if m.Name == "" {
			continue
		}
		url := config.RewriteMisconfiguredMCPAdvertise(runtime.SubstVars(m.URL, vars))
		cmd := runtime.SubstVars(m.Command, vars)
		if url == "" && cmd == "" {
			continue
		}
		out = append(out, sandbox.MCPServerSpec{
			Name:    m.Name,
			URL:     url,
			Headers: runtime.SubstMap(m.Headers, vars),
			Command: cmd,
			Args:    runtime.SubstSlice(m.Args, vars),
			Env:     runtime.SubstMap(m.Env, vars),
		})
	}
	return out
}

func hasGraspToolSpec(specs []sandbox.MCPServerSpec) bool {
	for _, sp := range specs {
		if sp.Name == GraspToolMCP {
			return true
		}
	}
	return false
}
