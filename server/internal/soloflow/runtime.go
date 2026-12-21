package soloflow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/chatsession"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
)

// RestoreTarget is the stored state needed to decide when to restore a queue.
type RestoreTarget struct {
	Status    models.SoloStatus
	SandboxID uint
	RunID     *string
}

// RuntimePorts supply the existing chat, stored records and resident access.
type RuntimePorts[C any] struct {
	NewChat         func(id string, workflow bool) *C
	QueueOf         func(*C) *chatsession.Session[*Turn]
	ChatReady       func() bool
	IngestImages    func(context.Context, []models.PromptImage) ([]models.PromptImage, error)
	LoadSession     func(string) (RestoreTarget, error)
	SessionIDs      func(uint) []string
	SandboxState    func(uint) (models.SandboxStatus, error)
	Settle          func(sessionID, turnID string) (bool, error)
	Workflow        *chatsession.WorkflowTurns
	SettleWorkflow  func(context.Context, chatsession.WorkflowReceipt) error
	RecoverWorkflow func(context.Context, chatsession.WorkflowReceipt) (bool, error)
}

// Runtime owns the worker registry and recovery of persisted Solo turns.
type Runtime[C any] struct {
	mu      *sync.Mutex
	chats   map[string]*C
	ports   RuntimePorts[C]
	pending *chatsession.PendingStore

	restoreMu          sync.Mutex
	deferredRestores   map[string]bool
	deferredSteers     map[string]map[string]SteerRecovery
	restoreEnabled     bool
	soloScanFailed     bool
	workflowScanFailed bool
}

// NewRuntime records the previous process's pending queues before new turns can enter.
func NewRuntime[C any](mu *sync.Mutex, pending *chatsession.PendingStore, ports RuntimePorts[C]) *Runtime[C] {
	r := &Runtime[C]{mu: mu, chats: make(map[string]*C), ports: ports, pending: pending}
	r.deferredRestores = make(map[string]bool)
	r.deferredSteers = make(map[string]map[string]SteerRecovery)
	if _, keys, err := r.loadSoloQueues(); err == nil {
		for _, id := range keys {
			r.deferredRestores[id] = true
		}
	} else {
		r.soloScanFailed = true
		log.Error().Err(err).Msg("scan Solo queues before admission")
	}
	if ports.Workflow != nil {
		if rows, err := ports.Workflow.Unfinished(context.Background()); err == nil {
			for _, row := range rows {
				r.deferredRestores[row.SessionID] = true
			}
		} else {
			r.workflowScanFailed = true
			log.Error().Err(err).Msg("scan workflow queues before admission")
		}
	}
	return r
}

// PendingStore is the persistence store used by each of this runtime's workers.
func (r *Runtime[C]) PendingStore() *chatsession.PendingStore { return r.pending }

// Lookup returns the existing chat without creating a worker.
func (r *Runtime[C]) Lookup(id string) *C {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.chats[id]
}

// Acquire creates the chat and its worker once, under the registry lock.
func (r *Runtime[C]) Acquire(id string, workflow bool) *C {
	r.mu.Lock()
	defer r.mu.Unlock()
	c := r.chats[id]
	if c == nil {
		c = r.ports.NewChat(id, workflow)
		r.chats[id] = c
	}
	return c
}

// Forget discards the registry entry at the end of a session's lifetime.
func (r *Runtime[C]) Forget(id string) {
	r.mu.Lock()
	delete(r.chats, id)
	r.mu.Unlock()
}

// ActiveCount reports chats with a running or queued turn.
func (r *Runtime[C]) ActiveCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, c := range r.chats {
		if !r.ports.QueueOf(c).Ready() {
			n++
		}
	}
	return n
}

// Deferred reports whether an older process left turns waiting for recovery.
func (r *Runtime[C]) Deferred(id string) bool {
	r.restoreMu.Lock()
	defer r.restoreMu.Unlock()
	return r.deferredRestores[id]
}

// SoloRecoveryPending gates admission and status reads until the first scan
// succeeds. Only Deferred identifies actual work that may wake a resident.
func (r *Runtime[C]) SoloRecoveryPending(id string) bool {
	r.restoreMu.Lock()
	defer r.restoreMu.Unlock()
	return r.recoveryPendingLocked(id, false)
}

func (r *Runtime[C]) recoveryPendingLocked(id string, workflow bool) bool {
	if workflow {
		return r.workflowScanFailed || r.deferredRestores[id]
	}
	return r.soloScanFailed || r.deferredRestores[id]
}

// Enqueue admits a turn after the previous queue has recovered.
func (r *Runtime[C]) Enqueue(id string, turn *Turn) (int, error) {
	r.restoreMu.Lock()
	defer r.restoreMu.Unlock()
	if r.recoveryPendingLocked(id, turn.Workflow != nil) {
		return 0, apperr.New(http.StatusServiceUnavailable, apperr.SessionRecovering, "workspace and message queue are recovering; retry shortly", nil)
	}
	images, err := r.ports.IngestImages(context.Background(), turn.Images)
	if err != nil {
		return 0, fmt.Errorf("ingest attachments: %w", err)
	}
	if !r.ports.ChatReady() {
		return 0, errors.New("solo chat unavailable")
	}
	if turn.Workflow == nil {
		turn.ID = uuid.NewString()
	}
	turn.Text = strings.TrimSpace(turn.Text)
	turn.Images = images
	n, err := r.ports.QueueOf(r.Acquire(id, turn.Workflow != nil)).Enqueue(turn, nil)
	if errors.Is(err, errAcceptanceUnknown) {
		// Hold off later inputs until the committed queue tail is known.
		r.deferredRestores[id] = true
	}
	return n, err
}

// RestoreQueuedTurns returns unfinished turns from the previous process to their FIFO.
func (r *Runtime[C]) RestoreQueuedTurns() {
	r.restoreMu.Lock()
	defer r.restoreMu.Unlock()
	if !r.ports.ChatReady() {
		return
	}
	if r.restoreEnabled && !r.soloScanFailed && !r.workflowScanFailed && len(r.deferredRestores) == 0 {
		return
	}
	// The workflow receipts have their own store. An unavailable Solo
	// pending queue must not disable workflow recovery or future retries.
	r.restoreEnabled = true
	r.restoreWorkflowQueuesLocked(nil)
	// Both startup reads can fail before we know any session IDs. Give a
	// brief outage time to clear, then let polling or admission retry.
	for retry := 1; r.workflowScanFailed && retry < 3; retry++ {
		time.Sleep(time.Duration(retry) * 25 * time.Millisecond)
		r.restoreWorkflowQueuesLocked(nil)
	}
	r.restoreSoloQueuesLocked()
}

// If the initial scan failed, no new Solo turn has been admitted. The first
// successful read therefore identifies all queues belonging to the old process.
func (r *Runtime[C]) restoreSoloQueuesLocked() {
	sessions, keys, err := r.loadSoloQueues()
	if err != nil {
		log.Error().Err(err).Msg("solo: load queued turns failed")
		return
	}
	if r.soloScanFailed {
		for _, id := range keys {
			r.deferredRestores[id] = true
		}
		r.soloScanFailed = false
	}
	for _, id := range keys {
		if !r.deferredRestores[id] {
			continue // Already accepted into this process's live FIFO.
		}
		r.restoreSessionLocked(id, sessions[id])
	}
}

// A transient read can affect either the pre-admission scan or the startup
// restore. Retry only the read, never replay an already restored live FIFO.
func (r *Runtime[C]) loadSoloQueues() (map[string][]chatsession.PendingTurn, []string, error) {
	sessions, keys, err := r.pending.Load(PendingSurface)
	for retry := 1; err != nil && retry < 3; retry++ {
		time.Sleep(time.Duration(retry) * 25 * time.Millisecond)
		sessions, keys, err = r.pending.Load(PendingSurface)
	}
	return sessions, keys, err
}

func (r *Runtime[C]) restoreSessionLocked(id string, stored []chatsession.PendingTurn) {
	target, err := r.ports.LoadSession(id)
	if err != nil {
		var failure *apperr.Error
		if !errors.As(err, &failure) || failure.Code != apperr.SessionNotFound {
			log.Warn().Err(err).Str("session", id).Msg("solo: defer unreadable session")
			return
		}
	}
	if err != nil || target.Status == models.SoloStatusClosed || target.Status == models.SoloStatusError {
		_ = r.clearDeferredLocked(id)
		return
	}
	// A restored guest can be running while ACP is still unavailable. Handing
	// the queue to a worker now would mark its first turn started before it
	// can be delivered and a second restart would settle it as interrupted.
	if target.Status != models.SoloStatusRunning {
		return
	}
	if r.ports.SandboxState != nil && target.SandboxID != 0 {
		if state, err := r.ports.SandboxState(target.SandboxID); err != nil || state != models.SandboxStatusRunning {
			return
		}
	}
	turns, err := r.interruptedTurns(id, stored)
	if err != nil {
		log.Warn().Err(err).Str("session", id).Msg("solo: defer interrupted turn settlement")
		return
	}
	if len(turns) == 0 {
		_ = r.clearDeferredLocked(id)
		return
	}
	delete(r.deferredRestores, id)
	r.ports.QueueOf(r.Acquire(id, target.RunID != nil)).Restore(turns)
	log.Info().Str("session", id).Int("turns", len(turns)).Msg("solo: queued turns restored")
}

func (r *Runtime[C]) interruptedTurns(id string, stored []chatsession.PendingTurn) ([]*Turn, error) {
	var turns []*Turn
	for _, t := range stored {
		var q Turn
		if err := json.Unmarshal(t.Payload, &q); err != nil || q.ID == "" {
			log.Warn().Err(err).Str("session", id).Str("turn", t.ID).Msg("solo: unreadable queued turn skipped")
			continue
		}
		if q.SteerTargetID != "" {
			// A crash can leave the intent after the running Agent consumed
			// this input. There is no independent turn to settle or replay.
			log.Warn().Str("session", id).Str("turn", q.ID).Str("target", q.SteerTargetID).
				Msg("solo: skip steering with unknown delivery outcome")
			continue
		}
		if t.Started {
			settled, err := r.ports.Settle(id, q.ID)
			if err != nil {
				return nil, err
			}
			if settled {
				continue
			}
		}
		turns = append(turns, &q)
	}
	return turns, nil
}

// RetryDeferredRestores restores queues waiting on the newly recovered resident.
func (r *Runtime[C]) RetryDeferredRestores(sandboxID uint) {
	r.restoreMu.Lock()
	defer r.restoreMu.Unlock()
	if !r.restoreEnabled {
		return
	}
	if r.soloScanFailed {
		r.restoreSoloQueuesLocked()
	}
	if !r.workflowScanFailed && len(r.deferredRestores) == 0 {
		return
	}
	targets := make(map[string]bool)
	for _, id := range r.ports.SessionIDs(sandboxID) {
		if !r.deferredRestores[id] {
			continue
		}
		target, err := r.ports.LoadSession(id)
		if err != nil {
			continue
		}
		if target.RunID != nil {
			targets[id] = true
			continue
		}
		stored, _, err := r.pending.Load(PendingSurface)
		if err == nil {
			r.restoreSessionLocked(id, stored[id])
		}
	}
	r.restoreWorkflowQueuesLocked(targets)
}

// ClearDeferred drops the saved queue before an ended session can recover it.
func (r *Runtime[C]) ClearDeferred(id string) error {
	r.restoreMu.Lock()
	defer r.restoreMu.Unlock()
	if !r.deferredRestores[id] && !r.soloScanFailed {
		return nil
	}
	return r.clearDeferredLocked(id)
}

func (r *Runtime[C]) clearDeferredLocked(id string) error {
	if err := r.pending.Clear(PendingSurface, id); err != nil {
		log.Warn().Err(err).Str("session", id).Msg("solo: clear deferred queue failed")
		return apperr.Wrap(err, http.StatusServiceUnavailable, apperr.APIServiceUnavailable, "could not clear the message queue", nil)
	}
	delete(r.deferredRestores, id)
	delete(r.deferredSteers, id)
	return nil
}

// Subscribe delivers the current queue state, then the requested replay and live events.
func Subscribe(queue *chatsession.Session[*Turn], stream *chatsession.Stream, after int, live func(map[string]any, bool), session func(map[string]any)) (<-chan chatsession.Event, func()) {
	return stream.Subscribe(func() (map[string]any, bool) {
		snapshot := queue.Snapshot()
		state := snapshot.QueueState()
		live(state, snapshot.Busy)
		session(state)
		return state, snapshot.Busy
	}, after)
}
