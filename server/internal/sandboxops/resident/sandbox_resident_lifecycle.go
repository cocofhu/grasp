package resident

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	sandboxrecord "github.com/cocofhu/grasp/internal/sandbox/record"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	sandboxrecords "github.com/cocofhu/grasp/internal/sandbox"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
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
func (s *Service) restartSoloAgent(ctx context.Context, id uint) error {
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
func (s *Service) ChatWithTimeout(ctx context.Context, id uint, text string, images []models.PromptImage, timeout time.Duration, execution *models.ChatExecution, onEvent func(json.RawMessage)) (*models.TokenUsage, models.TokenUsageByModel, error) {
	return s.runSoloChat(ctx, id, timeout, execution, soloClaim{}, func(ctx context.Context, live *liveSandbox) (*sandbox.ChatResult, error) {
		return live.acp.ChatStream(ctx, text, images, onEvent)
	})
}

// RecoverWorkflowTurn reattaches to the current resident without waking or
// creating a replacement for a turn that belonged to the original bridge.
func (s *Service) RecoverWorkflowTurn(ctx context.Context, id uint, execution *models.ChatExecution, onEvent func(json.RawMessage)) (*models.TokenUsage, models.TokenUsageByModel, error) {
	scope := models.WorkflowTurnScopeFromContext(ctx)
	return s.runSoloChat(ctx, id, 0, execution, soloClaim{replay: true}, func(ctx context.Context, live *liveSandbox) (*sandbox.ChatResult, error) {
		reader := sandbox.NewEventLogReader(live.sb.Host, live.sb.Port, live.sb.Password)
		return live.acp.RecoverWorkflowTurn(ctx, scope.TurnID, reader, onEvent)
	})
}

// A restored workflow belongs to a run. A manual Solo control operation
// belongs to the thread, whose artifact run has a separate random id.
type soloClaim struct {
	replay   bool
	threadID string
}

func (s *Service) runSoloChat(ctx context.Context, id uint, timeout time.Duration, execution *models.ChatExecution, claim soloClaim, chat func(context.Context, *liveSandbox) (*sandbox.ChatResult, error)) (*models.TokenUsage, models.TokenUsageByModel, error) {
	ls, row, err := s.claimSoloChat(ctx, id, claim)
	if err != nil {
		return nil, nil, err
	}
	defer func() {
		s.mu.Lock()
		ls.busy = false
		s.mu.Unlock()
		s.MarkModelActivity(id)
	}()
	var chatCtx context.Context
	var cancel context.CancelFunc
	if timeout > 0 {
		chatCtx, cancel = context.WithTimeout(ctx, timeout)
	} else {
		chatCtx, cancel = context.WithCancel(ctx)
	}
	defer cancel()
	result, err := s.codex.Turn(chatCtx, id, func() (*sandbox.ChatResult, error) {
		ls.acp.WithExecution(execution)
		result, err := chat(chatCtx, ls)
		recordTurnUsage(chatCtx, s.ledger, sandboxChatUsage(chatCtx, row.ThreadID, row.ID), result, err)
		return result, err
	})
	return s.soloChatUsageResult(chatCtx, id, ls, result, err)
}

func (s *Service) claimSoloChat(ctx context.Context, id uint, claim soloClaim) (*liveSandbox, *sandboxrecord.Resident, error) {
	unlock, err := s.lockSoloRecovery(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	defer unlock()
	if !claim.replay {
		if _, _, err := s.ensureRunningLocked(ctx, id); err != nil {
			return nil, nil, err
		}
	}
	ls, row, err := s.ensureConnected(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	if (claim.threadID != "" && row.ThreadID != claim.threadID) ||
		(claim.replay && claim.threadID == "" && row.RunID != models.WorkflowTurnScopeFromContext(ctx).RunID) {
		return nil, nil, prompts.NewError(prompts.StatusRestartStopped, nil)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if ls.busy || ls.switching {
		return nil, nil, fmt.Errorf("sandbox busy")
	}
	ls.busy = true
	return ls, row, nil
}

func (s *Service) soloChatUsageResult(chatCtx context.Context, id uint, ls *liveSandbox, result *sandbox.ChatResult, err error) (*models.TokenUsage, models.TokenUsageByModel, error) {
	if result == nil {
		return nil, nil, err
	}
	if result.SessionReset {
		log.Warn().Uint("sandbox", id).Msg("coding agent replaced its native session; next Solo turn carries dialogue context")
		s.soloResident.records.MarkSandboxSessionReset(id)
	}
	// A partial reply is not a completed turn. ChatStream preserves it with a
	// nil error for callers that inspect Interrupted; this usage-only API must
	// surface an unexpected interruption before discarding that flag. Explicit
	// cancellation and terminal timeout outcomes retain their existing handling.
	if err == nil && result.Interrupted && result.StopReason == sandbox.ACPStopUnset && chatCtx.Err() == nil {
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
		case result.StopReason == sandbox.ACPStopRefusal:
			err = prompts.NewError(prompts.StatusTurnRefused, nil)
		default:
			err = prompts.NewError(prompts.StatusTurnFailed, nil)
		}
	}
	return models.CloneTokenUsage(result.Usage), models.CloneTokenUsageByModel(result.UsageByModel), err
}
func (s *Service) Cancel(id uint) {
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
func (s *Service) ensureConnected(ctx context.Context, id uint) (*liveSandbox, *sandboxrecord.Resident, error) {
	row, err := sandboxrecords.NewRecords(s.db).Get(id)
	if err != nil {
		return nil, nil, fmt.Errorf("sandbox not found")
	}
	if row.Purpose != models.SandboxPurposeSolo {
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
	effective, err := s.soloResident.appliedAgent(row, ls, s.effectiveAgent(agent))
	if err != nil {
		return nil, nil, err
	}
	bindings, err := s.currentSandboxBindings(effective, row.Repos)
	if err != nil {
		return nil, nil, err
	}
	s.mu.Lock()
	err = checkAppliedBindings(bindings, row, ls)
	s.mu.Unlock()
	if err != nil {
		return nil, nil, err
	}
	agent = effective
	if ls != nil && ls.acp != nil && ls.acp.IsConnected() {
		return ls, row, nil
	}
	sb, acp, err := s.launcher.ReconnectResident(ctx, residentReconnectTarget{
		RunID: row.RunID, ID: id, Name: row.Name, Password: row.Token, Profile: row.Profile, Agent: agent,
		NotRunning:  func() error { return errSandboxNotRunning(string(row.Status)) },
		PlatformMCP: func() []sandbox.MCPServerSpec { return s.soloResident.platformMCP(row) },
		Language:    func() lang.Tag { return s.soloLanguage(row) },
	})
	if err != nil {
		return nil, nil, err
	}
	var prepared *sandboxapi.PreparedLaunch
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
	s.codex.AfterAttach(id, sb, agent.AcpBackend, agent.Layout.ConfigRoot, agent.ModelBinding, s.modelBinding)
	return ls, row, nil
}

// Stop uses the same save-before-release transition as automatic idle recovery.
func (s *Service) Stop(ctx context.Context, id uint) error {
	return s.Reclaim(ctx, id)
}

func (s *Service) cleanupFailure(id uint, err error, workloadReleased bool) error {
	message := prompts.StoredFailureText(s.Language(id), prompts.NewError(prompts.StatusCleanupPending, prompts.Args{"Detail": err}))
	return errors.Join(err, sandboxrecords.NewRecords(s.db).RecordCleanupFailure(id, message, workloadReleased))
}

// releaseSandboxScope frees the namespace when a Solo sandbox leaves.
func (s *Service) releaseSandboxScope(purpose models.SandboxPurpose, runID, reason string) {
	if s.soloScope != nil {
		s.soloScope.ReleaseSolo(purpose, runID, reason)
	}
}

type idleSweeper interface {
	CleanupIdle(context.Context) (int, int)
	Run(context.Context)
	Sweep(context.Context)
	SweepRows(context.Context, []sandboxrecord.Resident)
}

type startupReconciler interface {
	ReconcileOnStartup(context.Context)
	Drop(context.Context, *sandboxrecord.Resident)
}

func (s *Service) CleanupIdle(ctx context.Context) (destroyed, skipped int) {
	return s.idleSweep.CleanupIdle(ctx)
}

func (s *Service) RunSweeper(ctx context.Context) {
	s.idleSweep.Run(ctx)
}

func (s *Service) sweepOnce(ctx context.Context) {
	s.idleSweep.Sweep(ctx)
}

func (s *Service) sweepRows(ctx context.Context, rows []sandboxrecord.Resident) {
	s.idleSweep.SweepRows(ctx, rows)
}

func (s *Service) ReconcileOnStartup(ctx context.Context, _ map[string]bool) {
	s.startup.ReconcileOnStartup(ctx)
}

func (s *Service) destroyLocalSandbox(ctx context.Context, row *sandboxrecord.Resident) {
	s.startup.Drop(ctx, row)
}

func (s *Service) isBusyRow(row *sandboxrecord.Resident) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	ls := s.live[row.ID]
	return ls != nil && (ls.busy || ls.switching)
}

func (s *Service) teardownLive(id uint) {
	s.mu.Lock()
	ls := s.live[id]
	delete(s.live, id)
	s.mu.Unlock()
	s.codex.Forget(id)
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
