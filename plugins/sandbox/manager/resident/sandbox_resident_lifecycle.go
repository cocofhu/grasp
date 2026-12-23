package resident

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/prompts"
	conversationmsg "github.com/cocofhu/grasp/plugins/conversation/messages"
	"github.com/cocofhu/grasp/plugins/identity/usage/api/tokens"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	sandboxmsg "github.com/cocofhu/grasp/plugins/sandbox/messages"
	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
)

func chatUsageResult(chatCtx context.Context, client *gateway.ACPClient, result *gateway.ChatResult, err error) (*tokens.TokenUsage, tokens.TokenUsageByModel, error) {
	if result == nil {
		return nil, nil, err
	}
	// A partial reply is not a completed turn. ChatStream preserves it with a
	// nil error for callers that inspect Interrupted; this usage-only API must
	// surface an unexpected interruption before discarding that flag. Explicit
	// cancellation and terminal timeout outcomes retain their existing handling.
	if err == nil && result.Interrupted && result.StopReason == gateway.ACPStopUnset && chatCtx.Err() == nil {
		var closed error
		if !client.IsConnected() {
			closed = gateway.ErrConnClosed
		}
		if failure := strings.TrimSpace(result.ErrorText); failure == "" {
			err = prompts.NewError(sandboxmsg.StatusTurnInterrupted, prompts.Args{"Cause": closed})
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
		case result.StopReason == gateway.ACPStopRefusal:
			err = prompts.NewError(sandboxmsg.StatusTurnRefused, nil)
		default:
			err = prompts.NewError(conversationmsg.StatusTurnFailed, nil)
		}
	}
	return tokens.CloneTokenUsage(result.Usage), tokens.CloneTokenUsageByModel(result.UsageByModel), err
}

// Stop uses the same save-before-release transition as automatic idle recovery.
func (s *Service) Stop(ctx context.Context, id uint) error {
	return s.Reclaim(ctx, id)
}

func (s *Service) cleanupFailure(id uint, err error, workloadReleased bool) error {
	message := prompts.StoredFailureText(lang.EN, prompts.NewError(sandboxmsg.StatusCleanupPending, prompts.Args{"Detail": err}))
	return errors.Join(err, sandboxrecords.NewRecords(s.db).RecordCleanupFailure(id, message, workloadReleased))
}

type idleSweeper interface {
	CleanupIdle(context.Context, string) (sandboxapi.CleanupResult, error)
	Run(context.Context)
	Sweep(context.Context)
	SweepRows(context.Context, []sandboxrecord.Resident)
}

type startupReconciler interface {
	ReconcileOnStartup(context.Context)
	CheckAllocation(context.Context, sandboxrecord.Resident, string)
	RetryStarts(context.Context) bool
	DiscardRejected(context.Context, uint, string)
}

func (s *Service) CleanupIdle(ctx context.Context, owner string) (sandboxapi.CleanupResult, error) {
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

func (s *Service) ReconcileOnStartup(ctx context.Context) {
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
