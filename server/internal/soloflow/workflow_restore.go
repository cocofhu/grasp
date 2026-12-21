package soloflow

import (
	"context"
	"encoding/json"

	"github.com/rs/zerolog/log"

	"github.com/cocofhu/grasp/internal/chatsession"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
)

// DeferWorkflowSettlement keeps this process's unfinished receipts eligible
// for recovery after a bounded write retry. The database owns the queue.
func (r *Runtime[C]) DeferWorkflowSettlement(id string) {
	r.restoreMu.Lock()
	defer r.restoreMu.Unlock()
	r.deferredRestores[id] = true
}

// SteerRecovery retains the bridge outcome while the receipt store is unavailable.
type SteerRecovery struct {
	JoinedTo     string
	ReleaseClaim string
}

func (r *Runtime[C]) DeferSteer(sessionID, id string, recovery SteerRecovery) {
	r.restoreMu.Lock()
	defer r.restoreMu.Unlock()
	if r.deferredSteers[sessionID] == nil {
		r.deferredSteers[sessionID] = make(map[string]SteerRecovery)
	}
	r.deferredSteers[sessionID][id] = recovery
	r.deferredRestores[sessionID] = true
}

// RetryWorkflowSettlement allows a normal receipt poll to drive recovery.
// Startup recovery still waits for resident hooks to be ready.
func (r *Runtime[C]) RetryWorkflowSettlement(id string) {
	r.restoreMu.Lock()
	defer r.restoreMu.Unlock()
	if r.restoreEnabled && (r.workflowScanFailed || r.deferredRestores[id]) {
		r.restoreWorkflowQueuesLocked(map[string]bool{id: true})
	}
}

// CancelDeferredWorkflow settles receipts from a previous process before
// cancellation can discard their recovery state. A live worker owns its
// own result and must finish cancellation through the normal queue.
func (r *Runtime[C]) CancelDeferredWorkflow(ctx context.Context, id string) error {
	r.restoreMu.Lock()
	defer r.restoreMu.Unlock()
	if !r.deferredRestores[id] && !r.workflowScanFailed {
		return nil
	}
	if chat := r.Lookup(id); chat != nil && !r.ports.QueueOf(chat).Ready() {
		return nil
	}
	rows, err := r.ports.Workflow.UnfinishedSession(ctx, id)
	if err != nil {
		return err
	}
	for _, row := range rows {
		if _, err := r.workflowRestoreInput(ctx, row, true, false); err != nil {
			return err
		}
	}
	delete(r.deferredRestores, id)
	delete(r.deferredSteers, id)
	return nil
}

// restoreWorkflowQueuesLocked recovers interrupted deliveries from a prior
// process and locally deferred settlements without replaying saved replies.
func (r *Runtime[C]) restoreWorkflowQueuesLocked(only map[string]bool) {
	if r.ports.Workflow == nil {
		return
	}
	rows, err := r.ports.Workflow.Unfinished(context.Background())
	if err != nil {
		log.Error().Err(err).Msg("load workflow turns for recovery")
		return
	}
	// The first successful scan must recover every affected FIFO, even
	// when a different session triggered the retry.
	if r.workflowScanFailed {
		only = nil
	}
	sessions := make(map[string][]chatsession.WorkflowReceipt)
	for _, row := range rows {
		if r.workflowScanFailed {
			r.deferredRestores[row.SessionID] = true
		}
		if r.deferredRestores[row.SessionID] && (only == nil || only[row.SessionID]) {
			sessions[row.SessionID] = append(sessions[row.SessionID], row)
		}
	}
	r.workflowScanFailed = false
	for id, turns := range sessions {
		// Let the original worker relinquish all of its buffered copies
		// before restoring the durable tail once, in persisted order.
		if chat := r.Lookup(id); chat != nil && !r.ports.QueueOf(chat).Ready() {
			continue
		}
		if err := r.restoreWorkflowQueue(id, turns); err != nil {
			log.Error().Err(err).Str("session", id).Msg("restore workflow queue")
		}
	}
	for id := range r.deferredRestores {
		if _, restored := sessions[id]; restored || (only != nil && !only[id]) {
			continue
		}
		if target, err := r.ports.LoadSession(id); err == nil && target.RunID != nil {
			delete(r.deferredRestores, id)
			delete(r.deferredSteers, id)
		}
	}
}

func (r *Runtime[C]) restoreWorkflowQueue(id string, rows []chatsession.WorkflowReceipt) error {
	ctx := context.Background()
	target, err := r.ports.LoadSession(id)
	if err != nil {
		return err
	}
	ended := target.RunID == nil || target.Status == models.SoloStatusClosed || target.Status == models.SoloStatusError
	// A cancellation can commit before the session close, and the
	// independent cleanup scan can fail. Keep unreadable owners deferred.
	if !ended {
		allowed, err := r.ports.Workflow.CanDispatch(ctx, id, *target.RunID)
		if err != nil {
			return err
		}
		ended = !allowed
	}
	if !ended && target.Status == models.SoloStatusStarting {
		return nil // Keep queued receipts untouched until reconnect completes.
	}
	paused := target.Status == models.SoloStatusStopped || target.Status == models.SoloStatusStopping
	canAttach := !ended && !paused && target.SandboxID != 0 && r.ports.RecoverWorkflow != nil
	var ready []*Turn
	var active *Turn
	for _, row := range rows {
		q, err := r.workflowRestoreInput(ctx, row, ended || row.RunID != *target.RunID, canAttach)
		if err != nil {
			return err
		}
		if q == nil {
			continue
		}
		if q.RecoveredAt.IsZero() {
			ready = append(ready, q)
		} else {
			active = q
		}
	}
	if active != nil {
		ready = append([]*Turn{active}, ready...)
	}
	if len(ready) != 0 && (paused || target.SandboxID == 0) {
		return nil
	}
	delete(r.deferredRestores, id)
	delete(r.deferredSteers, id)
	if len(ready) != 0 {
		r.ports.QueueOf(r.Acquire(id, true)).Restore(ready)
	}
	return nil
}

func (r *Runtime[C]) restoreSteer(ctx context.Context, row *chatsession.WorkflowReceipt, ended bool) (bool, error) {
	recovery := r.deferredSteers[row.SessionID][row.ID]
	if row.Result != nil && row.Result.JoinedTurnID != "" {
		recovery.JoinedTo = row.Result.JoinedTurnID
	}
	if recovery.JoinedTo != "" {
		return true, r.ports.Workflow.Settle(ctx, row.SessionID, row.ID, models.WorkflowTurnJoined, models.WorkflowTurnResult{JoinedTurnID: recovery.JoinedTo})
	}
	if ended || row.Result == nil || row.Result.UserStopped || row.Result.SteerClaim == "" {
		return false, nil
	}
	claim := row.Result.SteerClaim
	if !row.Result.NotDispatched && recovery.ReleaseClaim != claim {
		return false, nil
	}
	if err := r.ports.Workflow.ReleaseSteer(ctx, row.SessionID, row.ID, claim); err != nil {
		return true, err
	}
	row.Status, row.Result = models.WorkflowTurnQueued, nil
	return false, nil
}

func (r *Runtime[C]) workflowRestoreInput(ctx context.Context, row chatsession.WorkflowReceipt, ended, canAttach bool) (*Turn, error) {
	if row.Status == models.WorkflowTurnSteering {
		if done, err := r.restoreSteer(ctx, &row, ended); done {
			return nil, err
		}
	}
	var q Turn
	if ended || (row.Result != nil && row.Result.UserStopped) || json.Unmarshal(row.Payload, &q) != nil || q.ID != row.ID || q.Workflow == nil || *q.Workflow != row.Scope() {
		return nil, r.ports.SettleWorkflow(ctx, row)
	}
	// Before workflow instructions had a separate transport, the automatic
	// prompt occupied the visible queue text. Never replay that text to viewers.
	if q.AllowCompletion && q.Instruction == "" && !q.WorkflowCaps.Clarify() {
		q.Instruction, q.InstructionImages = q.Text, q.Images
		q.Text, q.Images = prompts.Text(q.WorkflowLang, prompts.SessionFlowStep, nil), nil
	}
	if row.Status == models.WorkflowTurnQueued {
		return &q, nil
	}
	if canAttach && row.Status == models.WorkflowTurnRunning {
		attach, err := r.ports.RecoverWorkflow(ctx, row)
		if err != nil {
			return nil, err
		}
		if attach {
			q.RecoveredAt = row.UpdatedAt
			return &q, nil
		}
	}
	return nil, r.ports.SettleWorkflow(ctx, row)
}
