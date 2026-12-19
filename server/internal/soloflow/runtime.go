package soloflow

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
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
}

// RuntimePorts supply the existing chat, stored records and resident access.
type RuntimePorts[C any] struct {
	NewChat      func(id string) *C
	QueueOf      func(*C) *chatsession.Session[*Turn]
	ChatReady    func() bool
	IngestImages func(context.Context, []models.PromptImage) ([]models.PromptImage, error)
	LoadSession  func(string) (RestoreTarget, error)
	SessionIDs   func(uint) []string
	SandboxState func(uint) (models.SandboxStatus, error)
	Settle       func(sessionID, turnID string) (bool, error)
	ResumeStart  func(sessionID, turnID string) (time.Time, error)
	CanResume    func() bool
}

// Runtime owns the worker registry and recovery of persisted Solo turns.
type Runtime[C any] struct {
	mu      *sync.Mutex
	chats   map[string]*C
	ports   RuntimePorts[C]
	pending *chatsession.PendingStore

	restoreMu        sync.Mutex
	preparing        map[submission]chan struct{}
	deferredRestores map[string]bool
	restoreEnabled   bool
	soloScanFailed   bool
}

// NewRuntime records the previous process's pending queues before new turns can enter.
func NewRuntime[C any](mu *sync.Mutex, pending *chatsession.PendingStore, ports RuntimePorts[C]) *Runtime[C] {
	r := &Runtime[C]{mu: mu, chats: make(map[string]*C), ports: ports, pending: pending}
	r.preparing = make(map[submission]chan struct{})
	r.deferredRestores = make(map[string]bool)
	if _, keys, err := r.loadSoloQueues(); err == nil {
		for _, id := range keys {
			r.deferredRestores[id] = true
		}
	} else {
		r.soloScanFailed = true
		log.Error().Err(err).Msg("scan Solo queues before admission")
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
func (r *Runtime[C]) Acquire(id string) *C {
	r.mu.Lock()
	defer r.mu.Unlock()
	c := r.chats[id]
	if c == nil {
		c = r.ports.NewChat(id)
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
	return r.recoveryPendingLocked(id)
}

func (r *Runtime[C]) recoveryPendingLocked(id string) bool {
	return r.soloScanFailed || r.deferredRestores[id]
}

// ContentDigest fingerprints the original input before server-side enrichment.
func ContentDigest(v any) (string, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}

type submission struct{ sessionID, requestID string }

// BeginSubmission reserves the request before recovery locks or reference
// resolution. An identical retry waits for the durable receipt or rejection.
// Never hold the registry lock while waiting for the first submitter.
func (r *Runtime[C]) BeginSubmission(id, requestID, digest string) (string, func(), error) {
	key := submission{id, requestID}
	for {
		r.restoreMu.Lock()
		if done := r.preparing[key]; done != nil {
			r.restoreMu.Unlock()
			<-done
			continue
		}
		original, err := r.pending.Receipt(context.Background(), id, requestID, digest)
		if err != nil || original != "" {
			r.restoreMu.Unlock()
			return original, nil, err
		}
		done := make(chan struct{})
		r.preparing[key] = done
		r.restoreMu.Unlock()
		return "", func() {
			r.restoreMu.Lock()
			delete(r.preparing, key)
			close(done)
			r.restoreMu.Unlock()
		}, nil
	}
}

// LookupReceipt serializes the absence check with admission. A failed recovery
// scan must never tell the browser to retry an ambiguous request.
func (r *Runtime[C]) LookupReceipt(ctx context.Context, id, requestID, digest string) (string, bool, error) {
	r.restoreMu.Lock()
	defer r.restoreMu.Unlock()
	turn, err := r.pending.Receipt(ctx, id, requestID, digest)
	pending := r.preparing[submission{id, requestID}] != nil || r.recoveryPendingLocked(id)
	return turn, turn != "" || (err == nil && !pending), err
}

// AdmitFirst commits a new conversation and its initial plain-text task
// together. Only the creator starts a worker. A crash after commit leaves
// the complete FIFO for the ordinary startup recovery path.
func (r *Runtime[C]) AdmitFirst(id string, turn *Turn, publish func(save func(context.Context) error) error) error {
	r.restoreMu.Lock()
	defer r.restoreMu.Unlock()
	if r.recoveryPendingLocked(id) || !r.ports.ChatReady() {
		return apperr.New(http.StatusServiceUnavailable, apperr.SessionRecovering, "message queue is unavailable", nil)
	}
	turn.ID = uuid.NewString()
	payload, err := json.Marshal(turn)
	if err != nil {
		return err
	}
	entry := chatsession.PendingTurn{ID: turn.ID, Payload: payload, RequestID: turn.ClientMessageID, Digest: turn.RequestDigest}
	if err := publish(func(ctx context.Context) error {
		return r.pending.SaveFirst(ctx, PendingSurface, id, entry)
	}); err != nil {
		return err
	}
	r.ports.QueueOf(r.Acquire(id)).Restore([]*Turn{turn})
	return nil
}

// Enqueue admits a turn after the previous queue has recovered.
func (r *Runtime[C]) Enqueue(id string, turn *Turn) (int, error) {
	r.restoreMu.Lock()
	defer r.restoreMu.Unlock()
	if key, _ := turn.ReceiptKey(); key != "" {
		if turn.RequestDigest == "" {
			payload := *turn
			payload.ID = ""
			digest, err := ContentDigest(payload)
			if err != nil {
				return 0, err
			}
			turn.RequestDigest = digest
		}
		original, err := r.pending.Receipt(context.Background(), id, key, turn.RequestDigest)
		if err != nil {
			return 0, err
		}
		if original != "" {
			turn.ID = original
			return 0, nil
		}
	}
	if r.recoveryPendingLocked(id) {
		return 0, apperr.New(http.StatusServiceUnavailable, apperr.SessionRecovering, "workspace and message queue are recovering; retry shortly", nil)
	}
	images, err := r.ports.IngestImages(context.Background(), turn.Images)
	if err != nil {
		return 0, fmt.Errorf("ingest attachments: %w", err)
	}
	if !r.ports.ChatReady() {
		return 0, errors.New("solo chat unavailable")
	}
	turn.ID = uuid.NewString()
	turn.Images = images
	n, err := r.ports.QueueOf(r.Acquire(id)).Enqueue(turn, nil)
	return n, err
}

// RestoreQueuedTurns returns unfinished turns from the previous process to their FIFO.
func (r *Runtime[C]) RestoreQueuedTurns() {
	r.restoreMu.Lock()
	defer r.restoreMu.Unlock()
	if !r.ports.ChatReady() {
		return
	}
	if r.restoreEnabled && !r.soloScanFailed && len(r.deferredRestores) == 0 {
		return
	}
	r.restoreEnabled = true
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
	if err != nil || target.Status == models.SoloStatusStopping || target.Status == models.SoloStatusStopped || target.Status == models.SoloStatusClosed || target.Status == models.SoloStatusError {
		_ = r.clearDeferredLocked(id, undispatchedHandoff)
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
		_ = r.clearDeferredLocked(id, nil)
		return
	}
	delete(r.deferredRestores, id)
	r.ports.QueueOf(r.Acquire(id)).Restore(turns)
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
		if t.Started || !q.ResumeStartedAt.IsZero() {
			settled, err := r.reconcileStarted(id, &q)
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

// A persisted input may already be running on the guest. Only the worker
// reconnects, outside the admission lock and ahead of later turns.
func (r *Runtime[C]) reconcileStarted(id string, q *Turn) (bool, error) {
	if r.ports.ResumeStart != nil && !q.Command.ChangesContext() {
		started, err := r.ports.ResumeStart(id, q.ID)
		if err != nil {
			return false, err
		}
		// Activation can precede sandbox preparation by minutes. A handoff
		// still carrying its admission marker has never reached the agent.
		// A terminal transcript wins over a stale active snapshot.
		if q.HandoffContextID != nil && q.ResumeStartedAt.IsZero() {
			return started.IsZero(), nil
		}
		if !started.IsZero() && (r.ports.CanResume == nil || r.ports.CanResume()) {
			q.ResumeStartedAt = started
			return false, nil
		}
	}
	return r.ports.Settle(id, q.ID)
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
	if len(r.deferredRestores) == 0 {
		return
	}
	for _, id := range r.ports.SessionIDs(sandboxID) {
		if !r.deferredRestores[id] {
			continue
		}
		stored, _, err := r.pending.Load(PendingSurface)
		if err == nil {
			r.restoreSessionLocked(id, stored[id])
		}
	}
}

func recoveringTurn() error {
	return apperr.New(http.StatusServiceUnavailable, apperr.SessionRecovering, "waiting to reconnect to the active turn", nil)
}

// CancelDeferred cannot acknowledge cancellation of a possibly live guest
// operation until a worker has reattached. Keep its recovery record intact.
func (r *Runtime[C]) CancelDeferred(id string) error {
	r.restoreMu.Lock()
	defer r.restoreMu.Unlock()
	if !r.recoveryPendingLocked(id) {
		return nil
	}
	if r.ports.CanResume == nil || r.ports.CanResume() {
		return r.clearDeferredLocked(id, func(started bool, payload []byte) (bool, error) {
			var q Turn
			if json.Unmarshal(payload, &q) != nil || !q.ResumeStartedAt.IsZero() ||
				started && q.HandoffContextID == nil {
				return false, recoveringTurn()
			}
			return true, nil
		})
	}
	return r.clearDeferredLocked(id, undispatchedHandoff)
}

// ClearDeferred drops the saved queue before an ended session can recover it.
func (r *Runtime[C]) ClearDeferred(id string) error {
	r.restoreMu.Lock()
	defer r.restoreMu.Unlock()
	if !r.deferredRestores[id] && !r.soloScanFailed {
		return nil
	}
	return r.clearDeferredLocked(id, undispatchedHandoff)
}

func undispatchedHandoff(started bool, payload []byte) (bool, error) {
	var q Turn
	return !started || json.Unmarshal(payload, &q) == nil && q.HandoffContextID != nil && q.ResumeStartedAt.IsZero(), nil
}

func (r *Runtime[C]) clearDeferredLocked(id string, policy chatsession.ClearPolicy) error {
	if err := r.pending.Clear(PendingSurface, id, policy); err != nil {
		var appErr *apperr.Error
		if errors.As(err, &appErr) {
			return err
		}
		log.Warn().Err(err).Str("session", id).Msg("solo: clear deferred queue failed")
		return apperr.Wrap(err, http.StatusServiceUnavailable, apperr.APIServiceUnavailable, "could not clear the message queue", nil)
	}
	delete(r.deferredRestores, id)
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
