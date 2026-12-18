package resident

import (
	"context"
	"errors"
	"fmt"
	"strings"

	sandboxrecord "github.com/cocofhu/grasp/internal/sandbox/record"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	sandboxrecords "github.com/cocofhu/grasp/internal/sandbox"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
)

func firstRepoURL(repos []models.SessionRepo) string {
	if len(repos) == 0 {
		return ""
	}
	return repos[0].RepoURL
}

func chatUsageResult(chatCtx context.Context, client *sandbox.ACPClient, result *sandbox.ChatResult, err error) (*models.TokenUsage, models.TokenUsageByModel, error) {
	if result == nil {
		return nil, nil, err
	}
	// A partial reply is not a completed turn. ChatStream preserves it with a
	// nil error for callers that inspect Interrupted; this usage-only API must
	// surface an unexpected interruption before discarding that flag. Explicit
	// cancellation and terminal timeout outcomes retain their existing handling.
	if err == nil && result.Interrupted && result.StopReason == sandbox.ACPStopUnset && chatCtx.Err() == nil {
		var closed error
		if !client.IsConnected() {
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
	CleanupIdle(context.Context, string) (int, int)
	Run(context.Context)
	Sweep(context.Context)
	SweepRows(context.Context, []sandboxrecord.Resident)
}

type startupReconciler interface {
	ReconcileOnStartup(context.Context)
	CheckAllocation(context.Context, sandboxrecord.Resident, string)
	RetryStarts(context.Context) bool
}

func (s *Service) CleanupIdle(ctx context.Context, owner string) (destroyed, skipped int) {
	return s.idleSweep.CleanupIdle(ctx, owner)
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

func (s *Service) teardownLive(id uint) { s.disconnectSessions(id) }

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
