package conversationops

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	conversationcodes "github.com/cocofhu/grasp/plugins/conversation/api/errcodes"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	"github.com/cocofhu/grasp/plugins/storage/blob"
)

// RestoreTarget is the stored state needed to decide when to restore a queue.
type RestoreTarget struct {
	Status    sessionstate.Status
	SandboxID uint
}

// RuntimePorts supply the existing chat, stored records and resident access.
type RuntimePorts[C any] struct {
	NewChat           func(id string) *C
	QueueOf           func(*C) *turnqueue.Session[*Turn]
	ChatReady         func() bool
	IngestImages      func(context.Context, []blob.PromptImage) ([]blob.PromptImage, error)
	DiscardImages     func([]blob.PromptImage, []blob.PromptImage)
	LoadSession       func(string) (RestoreTarget, error)
	SessionIDs        func(uint) []string
	SandboxState      func(uint) (sandboxstate.SandboxStatus, error)
	CommitInterrupted func(sessionID string, turn *Turn) error
	Settle            func(sessionID, turnID, claim string) (bool, error)
	HasFinalReply     func(sessionID, turnID string) (bool, error)
	ResumeStart       func(sessionID, turnID string) (time.Time, error)
	CanResume         func() bool
}

// Runtime owns the worker registry and recovery of persisted Conversation turns.
type Runtime[C any] struct {
	mu      *sync.Mutex
	chats   map[string]*C
	ports   RuntimePorts[C]
	pending *turnqueue.PendingStore

	admissions turnqueue.Registry[*sessionAdmission]

	// Only protect recovery metadata. Never wait for a session, database
	// or sandbox while holding this lock.
	restoreMu        sync.Mutex
	restoreEnabled   bool
	deferredRestores map[string]bool
	// Non-nil until the first successful scan. A cancellation can complete
	// while the scan is reading a stale copy of that session's queue.
	clearedBeforeScan map[string]bool
}

// NewRuntime records the previous process's pending queues before new turns can enter.
func NewRuntime[C any](mu *sync.Mutex, pending *turnqueue.PendingStore, ports RuntimePorts[C]) *Runtime[C] {
	r := &Runtime[C]{mu: mu, chats: make(map[string]*C), ports: ports, pending: pending}
	r.deferredRestores = make(map[string]bool)
	if keys, err := r.pendingSessions(); err == nil {
		for _, id := range keys {
			r.deferredRestores[id] = true
		}
	} else {
		r.clearedBeforeScan = make(map[string]bool)
		log.Error().Err(err).Msg("scan Conversation queues before admission")
	}
	return r
}

// PendingStore is the persistence store used by each of this runtime's workers.
func (r *Runtime[C]) PendingStore() *turnqueue.PendingStore { return r.pending }

// Lookup returns the existing chat without creating a worker.
func (r *Runtime[C]) Lookup(id string) *C {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.chats[id]
}

// Acquire creates at most one worker per session. NewChat may read storage.
func (r *Runtime[C]) Acquire(id string) *C {
	if c := r.Lookup(id); c != nil {
		return c
	}
	_, unlock := r.lockSession(id)
	defer unlock()
	return r.acquireLocked(id)
}

func (r *Runtime[C]) acquireLocked(id string) *C {
	if c := r.Lookup(id); c != nil {
		return c
	}
	c := r.ports.NewChat(id)
	r.mu.Lock()
	r.chats[id] = c
	r.mu.Unlock()
	return c
}

// Forget discards the registry entry at the end of a session's lifetime.
func (r *Runtime[C]) Forget(id string) {
	_, unlock := r.lockSession(id)
	defer unlock()
	r.mu.Lock()
	delete(r.chats, id)
	r.mu.Unlock()
}

// ActiveCount reports chats with a running or queued turn.
func (r *Runtime[C]) ActiveCount() int {
	r.mu.Lock()
	chats := slices.Collect(maps.Values(r.chats))
	r.mu.Unlock()
	n := 0
	for _, c := range chats {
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

// ConversationRecoveryPending gates admission and status reads until the first scan
// succeeds. Only Deferred identifies actual work that may wake a resident.
func (r *Runtime[C]) ConversationRecoveryPending(id string) bool {
	_, unlock := r.lockSession(id)
	defer unlock()
	return r.recoveryPendingLocked(id)
}

// TurnStatesKnown permits status reads for an offline queue after the
// completed head has retired. A failed scan, unreadable FIFO or unresolved
// activation still has an ambiguous outcome.
func (r *Runtime[C]) TurnStatesKnown(ctx context.Context, id string) bool {
	_, unlock := r.lockSession(id)
	defer unlock()
	if !r.recoveryPendingLocked(id) {
		return true
	}
	if !r.Deferred(id) {
		return false
	}
	rows, err := r.pending.ReadQueue(ctx, id, true)
	if err != nil || len(rows) == 0 || rows[0].Started {
		return false
	}
	_, err = decodeSavedQueue(rows)
	return err == nil
}

func (r *Runtime[C]) recoveryPendingLocked(id string) bool {
	r.restoreMu.Lock()
	defer r.restoreMu.Unlock()
	return r.clearedBeforeScan != nil || r.deferredRestores[id]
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

// Every operation that may admit, restore or clear a FIFO serializes on
// its session. A lease covers waiters too, so the last unlock can reclaim
// the entry without racing a concurrent caller for the same session.
type sessionAdmission struct {
	mu        sync.Mutex
	preparing map[string]chan struct{}
}

// Idle is called only once the registry has no outstanding leases.
// Reservations survive the unlocked reference preparation interval.
func (a *sessionAdmission) Idle() bool { return len(a.preparing) == 0 }

func (r *Runtime[C]) lockSession(id string) (*sessionAdmission, func()) {
	a, release := r.admissions.AcquireOrCreate(id, func() *sessionAdmission {
		return &sessionAdmission{}
	})
	a.mu.Lock()
	return a, func() {
		a.mu.Unlock()
		release()
	}
}

// BeginSubmission reserves the request before recovery locks or reference
// resolution. An identical retry waits for the durable receipt or rejection.
func (r *Runtime[C]) BeginSubmission(id, requestID, digest string) (string, func(), error) {
	for {
		a, unlock := r.lockSession(id)
		if done := a.preparing[requestID]; done != nil {
			unlock()
			<-done
			continue
		}
		original, err := r.pending.Receipt(context.Background(), id, requestID, digest)
		if err != nil || original != "" {
			unlock()
			return original, nil, err
		}
		release, err := r.pending.HoldSubmission(id, requestID)
		if err != nil {
			unlock()
			return "", nil, err
		}
		done := make(chan struct{})
		if a.preparing == nil {
			a.preparing = make(map[string]chan struct{})
		}
		a.preparing[requestID] = done
		unlock()
		return "", func() {
			a, unlock := r.lockSession(id)
			release()
			delete(a.preparing, requestID)
			close(done)
			unlock()
		}, nil
	}
}

// LookupReceipt serializes the absence check with admission. A failed recovery
// scan must never tell the browser to retry an ambiguous request.
func (r *Runtime[C]) LookupReceipt(ctx context.Context, id, requestID, digest string) (string, bool, error) {
	_, unlock := r.lockSession(id)
	defer unlock()
	// Probe first: if a peer commits and releases during the look-up the
	// following receipt read will see its admission, never a false absence.
	pending := r.recoveryPendingLocked(id) || r.pending.Preparing(id, requestID)
	turn, err := r.pending.Receipt(ctx, id, requestID, digest)
	return turn, turn != "" || (err == nil && !pending), err
}

// AdmitFirst commits a new conversation and its initial plain-text task
// together. Only the creator starts a worker. A crash after commit leaves
// the complete FIFO for the ordinary startup recovery path.
func (r *Runtime[C]) AdmitFirst(id string, turn *Turn, publish func(save func(context.Context) error) error) error {
	_, unlock := r.lockSession(id)
	defer unlock()
	if r.recoveryPendingLocked(id) || !r.ports.ChatReady() {
		return apperr.New(http.StatusServiceUnavailable, conversationcodes.SessionRecovering, "message queue is unavailable", nil)
	}
	turn.ID = uuid.NewString()
	turn.Claim = uuid.NewString()
	payload, err := json.Marshal(turn)
	if err != nil {
		return err
	}
	entry := turnqueue.PendingTurn{ID: turn.ID, Payload: payload, RequestID: turn.ClientMessageID, Digest: turn.RequestDigest}
	if err := publish(func(ctx context.Context) error {
		return r.pending.SaveFirst(ctx, id, entry)
	}); err != nil {
		return err
	}
	r.ports.QueueOf(r.acquireLocked(id)).RestoreSaved([]*Turn{turn}, []turnqueue.PendingTurn{entry})
	return nil
}

// Check the durable receipt before ingesting any attachments.
func (r *Runtime[C]) replayAdmission(id string, turn *Turn) (bool, error) {
	if key, _ := turn.ReceiptKey(); key != "" {
		if turn.RequestDigest == "" {
			payload := *turn
			payload.ID = ""
			digest, err := ContentDigest(payload)
			if err != nil {
				return false, err
			}
			turn.RequestDigest = digest
		}
		original, err := r.pending.Receipt(context.Background(), id, key, turn.RequestDigest)
		if err != nil {
			return false, err
		}
		if original != "" {
			turn.ID, turn.ReceiptReplay = original, true
			return true, nil
		}
	}
	return false, nil
}

// Enqueue admits a turn after the previous queue has recovered.
func (r *Runtime[C]) Enqueue(id string, turn *Turn) (int, error) {
	_, unlock := r.lockSession(id)
	defer unlock()
	if replay, err := r.replayAdmission(id, turn); replay || err != nil {
		return 0, err
	}
	if r.recoveryPendingLocked(id) {
		return 0, apperr.New(http.StatusServiceUnavailable, conversationcodes.SessionRecovering, "workspace and message queue are recovering; retry shortly", nil)
	}
	if !r.ports.ChatReady() {
		return 0, errors.New("conversation unavailable")
	}
	input := turn.Images
	images, err := r.ports.IngestImages(context.Background(), input)
	if err != nil {
		return 0, fmt.Errorf("ingest attachments: %w", err)
	}
	turn.ID = uuid.NewString()
	turn.Claim = uuid.NewString()
	turn.Preparing = !turn.Command.ChangesContext()
	turn.Images = images
	if turn.Admission != nil && len(images) > 0 {
		refs := make(map[string]bool, len(images))
		for i, img := range images {
			if img.Ref != "" {
				refs[img.Ref] = refs[img.Ref] || input[i].Ref == ""
			}
		}
		turn.Admission.TurnID, turn.Admission.Attachments = turn.ID, refs
	}
	n, err := r.admitPrepared(id, turn)
	if err == nil {
		return n, nil
	}
	discard := func() {
		if r.ports.DiscardImages != nil {
			r.ports.DiscardImages(input, images)
		}
	}
	return r.resolveAdmissionError(id, turn, n, err, discard)
}

// resolveAdmissionError distinguishes a lost acknowledgement from a rejected
// write. Only discard images when the pending row cannot own them.
func (r *Runtime[C]) resolveAdmissionError(id string, turn *Turn, n int, err error, discard func()) (int, error) {
	if turn.ClientMessageID != "" {
		// A peer can win the receipt insert after both preflight reads.
		original, readErr := r.pending.Receipt(context.Background(), id, turn.ClientMessageID, turn.RequestDigest)
		if app, ok := errors.AsType[*apperr.Error](readErr); ok && app.Code == apperr.RequestConflict {
			discard()
			return 0, readErr
		}
		if readErr == nil && original != "" {
			if original != turn.ID {
				discard()
				turn.ID, turn.ReceiptReplay = original, true
				return 0, nil
			}
			// The owner committed this append and owns its attachments.
			// A receipt alone cannot confirm delivery of an inline steer.
			if turn.AdmissionClaim != "" && !turn.InlineSteer {
				return n, nil
			}
		}
		if turn.AdmissionClaim != "" && !turn.InlineSteer && !admissionRejected(err) && !errors.Is(err, turnqueue.ErrQueueFull) {
			return 0, recoveringTurn()
		}
	}
	// A rejected precondition rolls the transaction back. An uncertain
	// commit must retain its attachments until admission is reconciled.
	if admissionRejected(err) {
		discard()
	}
	if errors.Is(err, turnqueue.ErrQueueFull) {
		discard()
		return 0, apperr.New(http.StatusConflict, conversationcodes.ConversationQueueFull, "the Conversation queue is full; wait a moment", nil)
	}
	return n, err
}

func admissionRejected(err error) bool {
	if errors.Is(err, turnqueue.ErrEditExpired) {
		return true
	}
	app, ok := errors.AsType[*apperr.Error](err)
	return ok && (app.Code == apperr.RequestConflict || app.Code == conversationcodes.SessionBusy)
}

// RestoreQueuedTurns also finds turns committed after the startup scan by
// a previous controller that exited before starting its worker.
func (r *Runtime[C]) RestoreQueuedTurns() {
	if !r.ports.ChatReady() {
		return
	}
	r.restoreMu.Lock()
	r.restoreEnabled = true
	rescan := r.clearedBeforeScan != nil
	r.restoreMu.Unlock()
	if !rescan {
		r.discoverWaiting()
	}
	r.restoreMu.Lock()
	needed := r.clearedBeforeScan != nil || len(r.deferredRestores) != 0
	r.restoreMu.Unlock()
	if needed {
		r.restoreConversationQueues(nil)
	}
}

func (r *Runtime[C]) discoverWaiting() {
	if claims := r.pending.Claims(); claims != nil {
		if err := claims.SweepTransfers(); err != nil {
			log.Warn().Err(err).Msg("conversation: sweep abandoned queue transfers")
		}
	}
	keys, err := r.pending.WaitingSessions()
	if err != nil {
		log.Warn().Err(err).Msg("conversation: scan waiting queues")
		return
	}
	abandoned, err := r.pending.AbandonedSessions(func(id string) bool {
		chat := r.Lookup(id)
		return chat != nil && !r.ports.QueueOf(chat).Idle()
	})
	if err != nil {
		log.Warn().Err(err).Msg("conversation: scan abandoned activations")
	}
	for _, id := range append(keys, abandoned...) {
		_, unlock := r.lockSession(id)
		if chat := r.Lookup(id); chat == nil || r.ports.QueueOf(chat).Idle() {
			r.restoreMu.Lock()
			r.deferredRestores[id] = true
			r.restoreMu.Unlock()
		}
		unlock()
	}
}

// If the initial scan failed, no new Conversation turn has been admitted. Publish
// the entire set of old queues before opening admission to other sessions.
func (r *Runtime[C]) publishScan(keys []string) {
	r.restoreMu.Lock()
	defer r.restoreMu.Unlock()
	if r.clearedBeforeScan == nil {
		return
	}
	for _, id := range keys {
		if !r.clearedBeforeScan[id] {
			r.deferredRestores[id] = true
		}
	}
	r.clearedBeforeScan = nil
}

func (r *Runtime[C]) restoreConversationQueues(allowed map[string]bool) {
	// Only retry discovery if the initial read failed. Periodic recovery
	// already identified ready heads and expired leases by index.
	r.restoreMu.Lock()
	rescan := r.clearedBeforeScan != nil
	r.restoreMu.Unlock()
	if rescan {
		keys, err := r.pendingSessions()
		if err != nil {
			log.Error().Err(err).Msg("conversation: scan queued session IDs")
			return
		}
		r.publishScan(keys)
	}
	var keys []string
	if allowed != nil {
		keys = slices.Sorted(maps.Keys(allowed))
	} else {
		r.restoreMu.Lock()
		keys = slices.Sorted(maps.Keys(r.deferredRestores))
		r.restoreMu.Unlock()
	}
	for _, id := range keys {
		if !r.Deferred(id) {
			continue
		}
		// An unreadable FIFO remains deferred. Never synthesize an empty
		// snapshot or take a partial queue past the damaged entry.
		stored, err := r.pending.ReadQueue(context.Background(), id, true)
		if err != nil {
			// Retry only this read, never settlement or the external operation.
			stored, err = r.pending.ReadQueue(context.Background(), id, true)
		}
		if err != nil {
			log.Warn().Err(err).Str("session", id).Msg("conversation: defer unreadable queue")
			continue
		}
		r.restoreSession(id, stored)
	}
}

// Only a failure to enumerate session IDs justifies blocking all admission.
func (r *Runtime[C]) pendingSessions() ([]string, error) {
	keys, err := r.pending.PendingSessions()
	for retry := 1; err != nil && retry < 3; retry++ {
		time.Sleep(time.Duration(retry) * 25 * time.Millisecond)
		keys, err = r.pending.PendingSessions()
	}
	return keys, err
}

func (r *Runtime[C]) canRestoreHead(id string, payload []byte) bool {
	allowed, err := r.pending.Abandoned(payload)
	if err != nil {
		log.Warn().Err(err).Str("session", id).Msg("conversation: retry unreadable execution lock")
		return false
	}
	if !allowed {
		r.finishRecovery(id)
	}
	return allowed
}

func (r *Runtime[C]) sandboxOffline(target RestoreTarget) bool {
	if r.ports.SandboxState == nil || target.SandboxID == 0 {
		return false
	}
	state, err := r.ports.SandboxState(target.SandboxID)
	return err != nil || state != sandboxstate.SandboxStatusRunning
}

// A completed head has already committed its reply. Release its expired
// execution and retain unstarted inputs in the same fenced FIFO edit. A
// steering intent may have reached that operation and cannot run on its own.
func (r *Runtime[C]) retireCompletedHead(id string, stored []turnqueue.PendingTurn, snapshot []*Turn) {
	waiters := make([]turnqueue.PendingTurn, 0, len(stored)-1)
	for i := 1; i < len(stored); i++ {
		if snapshot[i].SteerTargetID == "" {
			waiters = append(waiters, stored[i])
		}
	}
	store := r.pending.Fenced()
	store.Expect(stored)
	if err := store.Save(id, waiters); err != nil {
		log.Warn().Err(err).Str("session", id).Msg("conversation: retry retiring completed turn")
		return
	}
	if len(waiters) == 0 {
		r.finishRecovery(id)
	}
}

func (r *Runtime[C]) restoreSession(id string, stored []turnqueue.PendingTurn) {
	_, unlock := r.lockSession(id)
	defer unlock()
	// A concurrent recovery or cancellation can win after the snapshot.
	if !r.Deferred(id) || r.reviewBlocksRecovery(id) {
		return
	}
	snapshot, err := decodeSavedQueue(stored)
	if err != nil {
		log.Warn().Err(err).Str("session", id).Msg("conversation: defer invalid queue")
		return
	}
	// Discovery may race a peer activating the head or appending a waiter.
	// Validate the owner on this exact snapshot. A takeover between the
	// scan and this read must be left alone even if the turn ID is unchanged.
	if len(stored) != 0 && stored[0].Started && !r.canRestoreHead(id, stored[0].Payload) {
		return
	}
	if len(stored) == 0 {
		if pending, err := r.pending.HasPending(id); err != nil {
			log.Warn().Err(err).Str("session", id).Msg("conversation: recheck missing queue")
		} else if !pending {
			r.finishRecovery(id)
		}
		return
	}
	target, err := r.ports.LoadSession(id)
	if err != nil {
		var failure *apperr.Error
		if !errors.As(err, &failure) || failure.Code != conversationcodes.SessionNotFound {
			log.Warn().Err(err).Str("session", id).Msg("conversation: defer unreadable session")
			return
		}
	}
	terminal := err != nil || target.Status == sessionstate.Closing || target.Status == sessionstate.Closed || target.Status == sessionstate.Error
	offline := !terminal && r.sandboxOffline(target)
	// A running sandbox uses the normal worker takeover and retry loop.
	// With no worker, persist a completed reply before clearing or deferring
	// the FIFO. Waiters must still wait for a running sandbox.
	if err == nil && (offline || terminal) && stored[0].Started && snapshot[0].PendingResult != nil {
		if err := r.commitInterrupted(id, snapshot[0]); err != nil {
			log.Warn().Err(err).Str("session", id).Msg("conversation: retry saved reply")
			return
		}
		if offline || len(stored) == 1 {
			r.retireCompletedHead(id, stored, snapshot)
			return
		}
	}
	if terminal {
		_ = r.clearDeferredLocked(id, stopUnfinished, stored)
		return
	}
	if offline {
		return
	}
	turns, err := r.interruptedTurns(id, snapshot, stored[0].Started)
	if err != nil {
		log.Warn().Err(err).Str("session", id).Msg("conversation: defer interrupted turn settlement")
		return
	}
	if len(turns) == 0 {
		_ = r.clearDeferredLocked(id, nil, stored)
		return
	}
	if err := r.ports.QueueOf(r.acquireLocked(id)).ClaimSaved(turns, stored); err != nil {
		log.Warn().Err(err).Str("session", id).Msg("conversation: defer queue takeover until next scan")
		return
	}
	r.finishRecovery(id)
	log.Info().Str("session", id).Int("turns", len(turns)).Msg("conversation: queued turns restored")
}

// Validate every entry before settling even the first interrupted turn.
// Replacing a partial snapshot would turn unreadable waiters into withdrawals.
func decodeSavedQueue(rows []turnqueue.PendingTurn) ([]*Turn, error) {
	turns := make([]*Turn, len(rows))
	for i, row := range rows {
		q := new(Turn)
		if err := json.Unmarshal(row.Payload, q); err != nil {
			return nil, fmt.Errorf("invalid queued turn %s: %w", row.ID, err)
		}
		if q.ID == "" || q.ID != row.ID || i != 0 && row.Started || !row.Started && q.ResumingTurn() {
			return nil, fmt.Errorf("inconsistent queued turn %s at position %d", row.ID, i)
		}
		if !row.Started {
			// A peer may reclaim a capacity-blocked takeover without running
			// interruptedTurns. Recheck the prior input before dispatch.
			q.RecoverInput = q.Preparing
			if q.Claim == "" {
				q.Claim = uuid.NewString()
			}
		}
		turns[i] = q
	}
	return turns, validateTurnOrder(turns)
}

func (r *Runtime[C]) interruptedTurns(id string, snapshot []*Turn, started bool) ([]*Turn, error) {
	var turns []*Turn
	for i, q := range snapshot {
		if q.SteerTargetID != "" {
			// A crash can leave the intent after the running Agent consumed
			// this input. There is no independent turn to settle or replay.
			log.Warn().Str("session", id).Str("turn", q.ID).Str("target", q.SteerTargetID).
				Msg("conversation: skip steering with unknown delivery outcome")
			continue
		}
		if i == 0 && started {
			settled, err := r.reconcileStarted(id, q)
			if err != nil {
				return nil, err
			}
			if settled {
				continue
			}
		} else if q.HandoffContextID == nil && !q.Command.ChangesContext() {
			// A waiter from an older process has not been activated yet.
			q.Preparing = true
		}
		// An active input may briefly be a waiter again during takeover.
		// Recheck even then, after the replacement claim is durable.
		q.RecoverInput = q.Preparing
		// Change the activation payload so that a former worker cannot
		// checkpoint dispatch, clear the queue or overwrite the result.
		q.Claim = uuid.NewString()
		turns = append(turns, q)
	}
	return turns, nil
}

// A persisted input may already be running on the guest. Only the worker
// reconnects, outside the admission lock and ahead of later turns.
func (r *Runtime[C]) reconcileStarted(id string, q *Turn) (bool, error) {
	if q.Preparing && q.ResumeStartedAt.IsZero() && q.PendingResult == nil {
		// A saved user row alone does not mean the guest saw a prompt.
		// The new worker will check for cancellation or a terminal write.
		return false, nil
	}
	if r.ports.ResumeStart != nil && !q.Command.ChangesContext() {
		started, err := r.ports.ResumeStart(id, q.ID)
		if err != nil {
			return false, err
		}
		if started.IsZero() && q.WorkerGeneration != "" && r.ports.HasFinalReply != nil {
			ok, err := r.ports.HasFinalReply(id, q.ID)
			if err != nil || ok {
				q.ConfirmOnly = ok
				return false, err
			}
		}
		if q.PendingResult != nil {
			return started.IsZero(), nil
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
	return r.ports.Settle(id, q.ID, q.Claim)
}

// RetryDeferredRestores restores queues waiting on the newly recovered resident.
func (r *Runtime[C]) RetryDeferredRestores(sandboxID uint) {
	r.restoreMu.Lock()
	enabled, rescan, pending := r.restoreEnabled, r.clearedBeforeScan != nil, len(r.deferredRestores) != 0
	r.restoreMu.Unlock()
	if !enabled {
		return
	}
	if rescan {
		r.restoreConversationQueues(nil)
		return
	}
	if !pending {
		return
	}
	allowed := make(map[string]bool)
	for _, id := range r.ports.SessionIDs(sandboxID) {
		if r.Deferred(id) {
			allowed[id] = true
		}
	}
	if len(allowed) != 0 {
		r.restoreConversationQueues(allowed)
	}
}

func recoveringTurn() error {
	return apperr.New(http.StatusServiceUnavailable, conversationcodes.SessionRecovering, "waiting to reconnect to the active turn", nil)
}

// localPending runs under admission. A peer may have changed the durable
// waiting order since the local pump last tried to acquire capacity.
func (r *Runtime[C]) localPending(id string) (*turnqueue.Session[*Turn], error) {
	chat := r.Lookup(id)
	if chat == nil {
		return nil, nil
	}
	queue := r.ports.QueueOf(chat)
	if err := queue.RefreshWaiting(); err != nil {
		return nil, err
	}
	if queue.Ready() {
		return nil, nil
	}
	return queue, nil
}

// CancelTurns selects a single worker under the admission lock. Do not
// cancel a local successor after dispatching a request to another worker.
func (r *Runtime[C]) CancelTurns(id string) error {
	_, unlock := r.lockSession(id)
	defer unlock()
	queue, err := r.localPending(id)
	if err != nil {
		return err
	}
	if queue != nil {
		// Do not retry a lost local write against a possible successor.
		err = queue.CancelChecked(true)
		if errors.Is(err, turnqueue.ErrQueueReplaced) {
			return r.checkRetiredCancel(id)
		}
		return err
	}
	return r.stopRemote(id, nil)
}

func (q *Turn) dispatched(started bool) bool {
	return !q.ResumeStartedAt.IsZero() || started && q.HandoffContextID == nil && !q.Preparing
}

// Removing an undispatched input fences its owner's dispatch checkpoint.
// Once dispatch wins, only an attached worker can confirm cancellation.
func cancelBeforeDispatch(started bool, payload []byte) (bool, error) {
	var q Turn
	if json.Unmarshal(payload, &q) != nil || q.dispatched(started) {
		return false, recoveringTurn()
	}
	return true, nil
}

// StopClosing excludes local admission while cancelling the worker. Another
// controller can still restart the chat, so guard the durable clear separately.
func (r *Runtime[C]) StopClosing(id string, guard func(context.Context) error) error {
	_, unlock := r.lockSession(id)
	defer unlock()
	queue, err := r.localPending(id)
	if err != nil {
		return err
	}
	if queue != nil {
		if err := guard(context.Background()); err != nil {
			return err
		}
		if err := queue.CancelChecked(true); err != nil {
			if errors.Is(err, turnqueue.ErrQueueReplaced) {
				// The close guard can authorize a fresh durable snapshot.
				return r.stopRemote(id, guard)
			}
			return err
		}
		// A draining worker needs its claim to save partial output.
		if !queue.Ready() {
			return nil
		}
	}
	return r.stopRemote(id, guard)
}

// ClearDeferred drops the saved queue before an ended session can recover it.
func (r *Runtime[C]) ClearDeferred(id string) error {
	_, unlock := r.lockSession(id)
	defer unlock()
	if !r.recoveryPendingLocked(id) {
		return nil
	}
	stored, head, err := r.remoteQueue(context.Background(), id)
	if err != nil {
		return r.finishClear(id, err)
	}
	if head != nil {
		return recoveringTurn()
	}
	return r.clearDeferredLocked(id, stopUnfinished, stored)
}

// No local worker remains to save a final status for these inputs.
func stopUnfinished(bool, []byte) (bool, error) { return true, nil }

func (r *Runtime[C]) clearDeferredLocked(id string, policy turnqueue.ClearPolicy, observed []turnqueue.PendingTurn) error {
	// The startup scan can predate an enqueue in another controller.
	// Only clear the snapshot that recovery actually reconciled.
	store := r.pending.Fenced()
	store.Expect(observed)
	err := store.Clear(id, policy)
	return r.finishClear(id, err)
}

func (r *Runtime[C]) finishClear(id string, err error) error {
	if err != nil {
		if errors.Is(err, turnqueue.ErrQueueReplaced) {
			r.finishRecovery(id)
			return nil
		}
		var appErr *apperr.Error
		if errors.As(err, &appErr) {
			return err
		}
		log.Warn().Err(err).Str("session", id).Msg("conversation: clear deferred queue failed")
		return apperr.Wrap(err, http.StatusServiceUnavailable, apperr.APIServiceUnavailable, "could not clear the message queue", nil)
	}
	r.finishRecovery(id)
	return nil
}

func (r *Runtime[C]) finishRecovery(id string) {
	r.restoreMu.Lock()
	defer r.restoreMu.Unlock()
	if r.clearedBeforeScan != nil {
		r.clearedBeforeScan[id] = true
	}
	delete(r.deferredRestores, id)
}
