// Package turnqueue is the platform-authoritative controller shared by agent
// chat surfaces: one FIFO of pending turns, a single pump that runs them in
// order on a background context, Cancel, and the queue_state / turn_begin /
// turn_done / error control frames that let any client rebuild the dialogue
// after a reconnect. Surfaces plug in how a turn executes, how it is persisted
// and where frames go; a session never fails a turn because a viewer left.
package turnqueue

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rs/zerolog/log"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/kernel/i18n"
	conversationcodes "github.com/cocofhu/grasp/plugins/conversation/api/errcodes"
	conversationmsg "github.com/cocofhu/grasp/plugins/conversation/messages"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	conversationturn "github.com/cocofhu/grasp/plugins/conversation/records/api/turn"
	"github.com/cocofhu/grasp/plugins/storage/blob"
)

// DefaultCapacity caps pending (not-yet-started) turns. Aligned with the
// sandbox-gateway bridge PromptQueue (MaxPromptQueueItems=32).
const DefaultCapacity = 32

// Frame events published by a Session.
const (
	EventQueueState = "queue_state"
	EventTurnBegin  = "turn_begin"
	EventArtifact   = "artifact"
	EventTurnDone   = "turn_done"
	EventError      = "error"
)

// ItemView is the client-visible part of a queued turn.
type ItemView struct {
	Sender          string
	ID              string
	ClientMessageID string
	Text            string
	Images          []blob.PromptImage
	Annotations     []message.ReactAnnotation
	References      []chatref.Reference
}

// Frame renders the view in the queue_state / turn_begin item shape. Nil
// slices become empty so clients never drop attachment or annotation chips.
func (v ItemView) Frame() map[string]any {
	images := v.Images
	if images == nil {
		images = []blob.PromptImage{}
	}
	annotations := v.Annotations
	if annotations == nil {
		annotations = []message.ReactAnnotation{}
	}
	out := map[string]any{
		"id":          v.ID,
		"text":        v.Text,
		"images":      images,
		"annotations": annotations,
	}
	if v.Sender != "" {
		out["sender"] = v.Sender
	}
	if v.ClientMessageID != "" {
		out["clientMessageId"] = v.ClientMessageID
	}
	if len(v.References) > 0 {
		out["references"] = v.References
	}
	return out
}

// DropReason distinguishes a single user withdrawal from queue cleanup.
// A cleanup can also contain just one turn.
type DropReason int

const (
	DropCleanup DropReason = iota
	DropWithdrawal
)

// Config wires a Session to its surface. View, Execute and Publish are required.
type Config[T any] struct {
	// Capacity caps pending items; 0 means DefaultCapacity.
	Capacity int
	// View exposes the client-visible fields of an item.
	View func(T) ItemView
	// Execute runs one turn. ctx is cancelled by Cancel; interrupted reports a
	// turn that stopped early on its own (e.g. agent idle timeout).
	Execute func(ctx context.Context, item T) (interrupted bool, err error)
	// Publish emits a control frame; FrameExtra is already merged.
	Publish func(event string, payload map[string]any)
	// FrameExtra is merged into every queue_state and turn_begin (e.g. kind).
	FrameExtra map[string]any
	// TurnBeginExtra adds per-item fields to turn_begin.
	TurnBeginExtra func(T) map[string]any
	// HoldActive arms the heartbeat before publishing a started head.
	// An uncertain commit must relinquish the lease for recovery.
	HoldActive func(T) (func(retire bool), error)
	// BeforeTurn runs when an item becomes active, before turn_begin; done
	// closes when the turn ends.
	BeforeTurn func(item T, done <-chan struct{})
	// AfterTurn runs once Execute has returned, before turn_done / error.
	AfterTurn func(item T)
	// OnDropped receives pending items removed by Cancel(clearQueue=true).
	OnDropped func([]T)
	// OnIdle runs after the pump exits with nothing active or pending.
	OnIdle func()
	// Accept, Drop and Order persist changes before the queue exposes them.
	// They run under the state lock and must not call back into Session.
	// DecodeAdmission rebuilds the transactional guards on the queue owner.
	DecodeAdmission func([]byte) (T, Admit[T], error)
	Accept          func(item T) error
	Drop            func([]T, DropReason) error
	Order           func([]T) error
	// ValidateOrder checks a proposed reorder or steer promotion under the
	// state lock. It must be read-only and may run during a live delivery.
	ValidateOrder func([]T) error
	// ValidateRemoval checks a single withdrawal without blocking unrelated steering.
	ValidateRemoval func(T) error
	// CancelTurn asks the runtime to stop its turn (e.g. ACP cancel). Cancel
	// calls it even with no active item, to stop a turn started elsewhere.
	CancelTurn func()
	// BeforeCancel runs under the same state lock as CheckpointActive.
	// A failure must leave the active worker free to proceed or retry.
	BeforeCancel func(T, []T) error
	// MarkCancel supplies a durable replacement for an active operation that
	// must be cancelled again after a lost acknowledgement or a restart.
	MarkCancel func(T) (T, bool)
	// SteerTurn (optional) offers a pending item to the active turn (Steer).
	// It runs under the transition gate and must return once ctx ends, which
	// happens on cancel and shortly after the active turn ends; without it
	// every steer interrupts the active turn. A durable queue can call claim
	// once with a marked copy of item immediately before delivery. If it
	// returns false, do not offer the item. The session reports the error.
	SteerTurn func(ctx context.Context, active, item T, claim func(T) bool) SteerResult
	// SteerHandback returns a copy carrying the outcome for peer observers.
	SteerHandback func(active, item T, queued bool) T
	// RecordJoined stages an acknowledged delivery for the next queue write.
	// It runs under the persistence lock and must not perform I/O.
	RecordJoined func(T)
	// ErrorExtra (optional) adds fields to the error frame for a failed turn,
	// e.g. a machine-readable code. Its keys override message/interrupted.
	ErrorExtra func(err error) map[string]any
	// ExpectSnapshot seeds an optimistic writer with the rows read by recovery.
	ExpectSnapshot func([]PendingTurn)
	CheckSnapshot  func() (bool, error)
	// Persist (optional) receives the unfinished turns, the active one first,
	// whenever they change. A failed edit leaves the previous FIFO in place.
	// Calls are serialized and may hold the state lock. Do not re-enter Session.
	Persist func(active T, hasActive bool, pending []T) error
}

// The Agent may hold this gate for a full turn while processing an inline
// steer. A remote edit waiting behind it must be able to leave on shutdown.
type transitionGate chan struct{}

func (g transitionGate) Lock()   { g <- struct{}{} }
func (g transitionGate) Unlock() { <-g }

func (g transitionGate) lockContext(ctx context.Context) error {
	select {
	case g <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Session is one chat's FIFO and pump. Use New.
type Session[T any] struct {
	cfg        Config[T]
	generation uint64
	revision   uint64

	// Serialize native cancellation with active-turn boundaries. The provider
	// callback may read Snapshot, so it never runs under the state mutex.
	transitionMu transitionGate
	mu           sync.Mutex
	queue        []T
	active       T
	hasActive    bool
	cancelFn     context.CancelCauseFunc
	// turnCtx is the active turn's context; it ends with the turn.
	turnCtx context.Context
	pumping bool
	// cancelRequested is set by Cancel; the active turn saves partial output
	// as interrupted when it returns.
	cancelRequested bool
	// steerStop ends the steer delivery into the active turn, so a cancel
	// need not wait it out at the transition gate.
	steerStop context.CancelFunc
	// A claimed input may already have reached the active Agent.
	steerClaimID string
	// steerMarks holds the SteerMark* of pending items, by item id.
	steerMarks map[string]SteerMark
	// liveEvents is the in-flight stream kept for reconnect seeding by
	// surfaces whose runtime does not hold one.
	liveEvents []message.AcpEvent

	persistMu    sync.Mutex
	persistedRev uint64
	snapshotLost bool
	releaseClaim func(retire bool)
}

// persistState is the unfinished set at one revision.
type persistState[T any] struct {
	revision  uint64
	active    T
	hasActive bool
	pending   []T
}

// A generation distinguishes a discarded/re-created FIFO from its predecessor.
// It is process-local: reconnecting sockets receive a fresh authoritative head
// after a server restart, while every session in one process remains ordered.
var sessionGeneration atomic.Uint64

type sessionFrame struct {
	event   string
	payload map[string]any
}

// New builds a Session from cfg.
func New[T any](cfg Config[T]) *Session[T] {
	if cfg.Capacity <= 0 {
		cfg.Capacity = DefaultCapacity
	}
	return &Session[T]{cfg: cfg, generation: sessionGeneration.Add(1), transitionMu: make(transitionGate, 1)}
}

// Snapshot is the refresh-resume view of a session.
type Snapshot struct {
	Review            *conversationturn.ActionReview
	SessionGeneration uint64
	Revision          uint64
	Waiting           int
	Busy              bool
	Items             []map[string]any
	ActiveItem        map[string]any
}

// QueueState renders the snapshot as a queue_state payload.
func (sn Snapshot) QueueState() map[string]any {
	p := map[string]any{"waiting": sn.Waiting, "items": sn.Items, "busy": sn.Busy,
		"sessionGeneration": sn.SessionGeneration, "revision": sn.Revision}
	if sn.Review != nil {
		p["actionReview"] = sn.Review
	}
	if sn.ActiveItem != nil {
		p["activeItem"] = sn.ActiveItem
	}
	return p
}

// Admit inspects the locked queue before an item is added; a non-nil error
// rejects the item.
type Admit[T any] func(active T, hasActive bool, pending []T) error

// Queue validation errors are also exposed by the review and Conversation APIs.
var (
	ErrNotFound          = errors.New("item not found")
	ErrItemIDRequired    = errors.New("item id required")
	ErrItemIDsRequired   = apperr.New(http.StatusConflict, conversationcodes.QueueOrderRequired, "item ids required", nil)
	ErrRemoveActive      = errors.New("cannot remove active item")
	ErrItemCountMismatch = errors.New("item count mismatch")
	ErrDuplicateItemID   = apperr.New(http.StatusConflict, conversationcodes.QueueOrderDuplicate, "duplicate item id", nil)
	ErrPendingSave       = apperr.New(http.StatusServiceUnavailable, apperr.APIServiceUnavailable, "could not persist the message queue", nil)
	ErrQueueFull         = apperr.New(http.StatusConflict, conversationcodes.QueueFull, "the message queue is full; wait a moment", nil)
)

var errTurnPanicked = i18n.NewError(conversationmsg.StatusTurnPanicked, nil)

// Enqueue appends item, publishes queue_state and starts the pump when idle.
// It returns the pending count including item.
func (s *Session[T]) Enqueue(item T, admit Admit[T]) (int, error) {
	s.mu.Lock()
	if admit != nil {
		if err := admit(s.active, s.hasActive, s.queue); err != nil {
			s.mu.Unlock()
			return 0, err
		}
	}
	if len(s.queue) >= s.cfg.Capacity {
		s.mu.Unlock()
		return 0, ErrQueueFull
	}
	if s.cfg.Accept != nil {
		if err := s.cfg.Accept(item); err != nil {
			s.mu.Unlock()
			return 0, err
		}
	}
	if err := s.replacePendingLocked(append(s.queue, item)); err != nil {
		s.mu.Unlock()
		return 0, err
	}
	waiting := len(s.queue)
	startPump := !s.pumping
	if startPump {
		s.pumping = true
	}
	frame := s.queueFrameLocked(true)
	s.mu.Unlock()

	s.publish(frame)
	if startPump {
		go s.pump()
	}
	return waiting, nil
}

// Restore appends turns an earlier process had accepted and starts the pump.
// They were admitted before, so capacity is not checked again.
func (s *Session[T]) Restore(items []T) { s.RestoreSaved(items, nil) }

// RestoreSaved seeds the writer with the original durable snapshot before
// exposing recovered items to the pump or concurrent submissions.
func (s *Session[T]) RestoreSaved(items []T, stored []PendingTurn) {
	_ = s.restore(items, stored, false)
}

// ClaimSaved replaces a prior worker's claims before opening admission. If
// the snapshot changed, no local pump starts and recovery can rescan safely.
func (s *Session[T]) ClaimSaved(items []T, stored []PendingTurn) error {
	return s.restore(items, stored, true)
}

func (s *Session[T]) restore(items []T, stored []PendingTurn, claim bool) error {
	if len(items) == 0 {
		return nil
	}
	s.mu.Lock()
	if claim && (s.hasActive || len(s.queue) != 0) {
		s.mu.Unlock()
		return ErrQueueReplaced
	}
	if s.cfg.ExpectSnapshot != nil {
		s.cfg.ExpectSnapshot(stored)
	}
	if claim {
		// Claim ownership without activating the first waiter. A withdrawal
		// can run after publication but before the pump starts that item.
		if err := s.persist(persistState[T]{revision: s.revision + 1, pending: items}); err != nil {
			// No pump will run pumpExit to forget this failed claim. A later
			// admission must expect an empty queue, never the stale snapshot.
			if s.cfg.ExpectSnapshot != nil {
				s.cfg.ExpectSnapshot(nil)
			}
			s.mu.Unlock()
			return err
		}
	}
	s.queue = append(s.queue, items...)
	startPump := !s.pumping
	if startPump {
		s.pumping = true
	}
	frame := s.queueFrameLocked(true)
	s.mu.Unlock()

	s.publish(frame)
	if startPump {
		go s.pump()
	}
	return nil
}

// Remove drops one pending (not active) item.
func (s *Session[T]) Remove(id string) error {
	return s.remove(context.Background(), id, nil)
}

func (s *Session[T]) remove(ctx context.Context, id string, guard editGuard[T]) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return ErrItemIDRequired
	}
	if s.cfg.Drop != nil {
		if err := s.transitionMu.lockContext(ctx); err != nil {
			return err
		}
		defer s.transitionMu.Unlock()
	}
	s.mu.Lock()
	if err := guard.check(s.active, s.hasActive); err != nil {
		s.mu.Unlock()
		return err
	}
	if s.steerClaimID == id || (s.hasActive && s.cfg.View(s.active).ID == id) {
		s.mu.Unlock()
		return ErrRemoveActive
	}
	idx := s.indexLocked(id)
	if idx < 0 {
		s.mu.Unlock()
		return ErrNotFound
	}
	if s.cfg.ValidateRemoval != nil {
		if err := s.cfg.ValidateRemoval(s.queue[idx]); err != nil {
			s.mu.Unlock()
			return err
		}
	}
	if err := s.dropLocked(s.queue[idx:idx+1], slices.Delete(slices.Clone(s.queue), idx, idx+1), DropWithdrawal); err != nil {
		s.mu.Unlock()
		return err
	}
	delete(s.steerMarks, id)
	frame := s.queueFrameLocked(s.hasActive)
	s.mu.Unlock()
	s.publish(frame)
	return nil
}

// Both the remote preflight and the owning worker validate the same
// permutation. Only the owner can apply it under the mutation lock.
func orderedItems[T any](waiting map[string]T, ids []string) ([]T, error) {
	if len(ids) == 0 {
		return nil, ErrItemIDsRequired
	}
	if len(waiting) != len(ids) {
		return nil, ErrItemCountMismatch
	}
	reordered := make([]T, 0, len(ids))
	seen := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		item, ok := waiting[id]
		if !ok {
			return nil, ErrNotFound
		}
		if _, dup := seen[id]; dup {
			return nil, ErrDuplicateItemID
		}
		seen[id] = struct{}{}
		reordered = append(reordered, item)
	}
	return reordered, nil
}

// Reorder sets the pending order; ids must name every pending item once.
func (s *Session[T]) Reorder(ids []string) error {
	return s.reorder(context.Background(), ids, nil)
}

func (s *Session[T]) reorder(ctx context.Context, ids []string, guard editGuard[T]) error {
	if s.cfg.Order != nil {
		if err := s.transitionMu.lockContext(ctx); err != nil {
			return err
		}
		defer s.transitionMu.Unlock()
	}
	s.mu.Lock()
	if err := guard.check(s.active, s.hasActive); err != nil {
		s.mu.Unlock()
		return err
	}
	byID := make(map[string]T, len(s.queue))
	for _, it := range s.queue {
		byID[s.cfg.View(it).ID] = it
	}
	reordered, err := orderedItems(byID, ids)
	if err != nil {
		s.mu.Unlock()
		return err
	}
	if err := s.orderLocked(reordered); err != nil {
		s.mu.Unlock()
		return err
	}
	frame := s.queueFrameLocked(s.hasActive)
	s.mu.Unlock()
	s.publish(frame)
	return nil
}

// Cancel stops the active turn. With clearQueue the pending items are dropped
// too; otherwise the pump moves on to the next one.
func (s *Session[T]) Cancel(clearQueue bool) {
	_, _ = s.cancel(clearQueue, "", nil)
}

// CancelChecked reports a durable queue error to the owner.
func (s *Session[T]) CancelChecked(clearQueue bool) error {
	handled, err := s.cancel(clearQueue, "", nil)
	if !handled && err == nil {
		return ErrQueueReplaced
	}
	return err
}

// CancelActive cancels only the named active turn. The comparison and native
// cancel share the pump's transition gate, so a stale request cannot affect a
// later turn or clear its queue. Empty IDs never authorize cancellation.
func (s *Session[T]) CancelActive(turnID string, clearQueue bool) bool {
	cancelled, _ := s.CancelActiveChecked(turnID, clearQueue)
	return cancelled
}

// CancelActiveChecked distinguishes a stale target from a failed queue write.
func (s *Session[T]) CancelActiveChecked(turnID string, clearQueue bool) (bool, error) {
	if turnID == "" {
		return false, nil
	}
	return s.cancel(clearQueue, turnID, nil)
}

func (s *Session[T]) cancel(clearQueue bool, turnID string, guard editGuard[T]) (bool, error) {
	s.mu.Lock()
	if err := guard.check(s.active, s.hasActive); err != nil {
		s.mu.Unlock()
		return false, err
	}
	if s.steerStop != nil && (turnID == "" || s.hasActive && s.cfg.View(s.active).ID == turnID) {
		s.steerStop()
	}
	s.mu.Unlock()
	s.transitionMu.Lock()
	s.mu.Lock()
	if err := guard.check(s.active, s.hasActive); err != nil {
		s.mu.Unlock()
		s.transitionMu.Unlock()
		return false, err
	}
	// A capacity-blocked pump can retire between RefreshWaiting and this
	// gate. An empty session has neither settled nor cancelled anything.
	if !s.hasActive && len(s.queue) == 0 || turnID != "" && (!s.hasActive || s.cfg.View(s.active).ID != turnID) {
		s.mu.Unlock()
		s.transitionMu.Unlock()
		return false, nil
	}
	// Distinct stop controls can race while a cancelled worker drains.
	// Closing still needs to remove the waiters in that case.
	if !clearQueue && s.cancelRequested {
		s.mu.Unlock()
		s.transitionMu.Unlock()
		return true, nil
	}
	dropped, err := s.prepareCancelLocked(clearQueue)
	if err != nil {
		s.mu.Unlock()
		s.transitionMu.Unlock()
		return false, err
	}
	s.cancelRequested = true
	frame := s.queueFrameLocked(s.hasActive)
	cancelFn := s.cancelFn
	s.mu.Unlock()

	// Settle removed items before cancellation releases the active turn's
	// finalization (e.g. chat failure persistence against the same thread).
	// Keep the transition gate, but never the state mutex, across callbacks.
	if len(dropped) > 0 && s.cfg.OnDropped != nil {
		s.cfg.OnDropped(dropped)
	}
	// Cancel the captured turn before publishing: a slow viewer must never
	// postpone this request until a later turn has become the runtime's target.
	if cancelFn != nil {
		cancelFn(nil)
	}
	if s.cfg.CancelTurn != nil {
		s.cfg.CancelTurn()
	}
	s.transitionMu.Unlock()
	s.publish(frame)
	return true, nil
}

func (s *Session[T]) prepareCancelLocked(clearQueue bool) ([]T, error) {
	if s.cfg.BeforeCancel != nil {
		if err := s.cfg.BeforeCancel(s.active, s.queue); err != nil {
			s.retireReplacedLocked(err)
			return nil, err
		}
	}
	old := s.active
	marked := false
	if s.hasActive && s.cfg.MarkCancel != nil {
		s.active, marked = s.cfg.MarkCancel(old)
	}
	var dropped []T
	next := s.queue
	if clearQueue && len(next) > 0 {
		dropped, next = next, nil
	}
	if marked || len(dropped) > 0 {
		if err := s.dropLocked(dropped, next, DropCleanup); err != nil {
			s.active = old
			return nil, err
		}
		if clearQueue {
			clear(s.steerMarks)
		}
	}
	return dropped, nil
}

func (s *Session[T]) dropLocked(items, remaining []T, reason DropReason) error {
	if s.cfg.Drop != nil && len(items) != 0 {
		if err := s.cfg.Drop(items, reason); err != nil {
			return err
		}
	}
	return s.replacePendingLocked(remaining)
}

func (s *Session[T]) orderLocked(items []T) error {
	if s.cfg.ValidateOrder != nil {
		if err := s.cfg.ValidateOrder(items); err != nil {
			return err
		}
	}
	if s.cfg.Order != nil {
		if err := s.cfg.Order(items); err != nil {
			return err
		}
	}
	return s.replacePendingLocked(items)
}

// Snapshot returns the current queue view.
func (s *Session[T]) Snapshot() Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.snapshotLocked()
}

func (s *Session[T]) snapshotLocked() Snapshot {
	sn := Snapshot{SessionGeneration: s.generation, Revision: s.revision,
		Waiting: len(s.queue), Busy: s.hasActive, Items: s.itemsLocked()}
	if s.hasActive {
		sn.ActiveItem = s.cfg.View(s.active).Frame()
	}
	return sn
}

// RefreshWaiting drops a superseded local copy of a capacity-blocked FIFO.
// No execution owns a waiting queue. The next edit can claim the latest rows
// using the usual conditional write, even while the old pump is sleeping.
func (s *Session[T]) RefreshWaiting() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cfg.CheckSnapshot == nil || s.hasActive || len(s.queue) == 0 || isResuming(s.queue[0]) {
		return nil
	}
	s.persistMu.Lock()
	defer s.persistMu.Unlock()
	current, err := s.cfg.CheckSnapshot()
	if err != nil || current {
		return err
	}
	s.cfg.ExpectSnapshot(nil)
	s.queue = nil
	s.revision++
	return nil
}

// Ready reports no active turn and no pending items.
func (s *Session[T]) Ready() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.hasActive && len(s.queue) == 0
}

// Idle reports Ready with no pump running; an idle session may be discarded.
func (s *Session[T]) Idle() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.hasActive && len(s.queue) == 0 && !s.pumping
}

// Active returns the in-flight item.
func (s *Session[T]) Active() (T, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.active, s.hasActive
}

// CancelRequested reports whether Cancel was called during the active turn.
func (s *Session[T]) CancelRequested() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cancelRequested
}

// SetLiveEvents records the active turn's stream so far.
func (s *Session[T]) SetLiveEvents(events []message.AcpEvent) {
	s.mu.Lock()
	s.liveEvents = events
	s.mu.Unlock()
}

// SetLiveEventsIfActive records events as the active turn's stream and
// reports true; with no active turn it records nothing and reports false.
func (s *Session[T]) SetLiveEventsIfActive(events []message.AcpEvent) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.hasActive {
		return false
	}
	s.liveEvents = events
	return true
}

// View is one consistent read of a session: its active item and stream and
// the pending items, taken under one lock.
type View[T any] struct {
	Active     T
	HasActive  bool
	Pending    []T
	LiveEvents []message.AcpEvent
	Pumping    bool
	// SteerMarks are the SteerMark* of pending items, by item id.
	SteerMarks map[string]SteerMark
}

// View returns the session's current state.
func (s *Session[T]) View() View[T] {
	s.mu.Lock()
	defer s.mu.Unlock()
	v := View[T]{Active: s.active, HasActive: s.hasActive, Pending: append([]T(nil), s.queue...), Pumping: s.pumping}
	if len(s.steerMarks) > 0 {
		v.SteerMarks = maps.Clone(s.steerMarks)
	}
	if s.hasActive {
		v.LiveEvents = append([]message.AcpEvent(nil), s.liveEvents...)
	}
	return v
}

// LiveEvents returns the active turn's recorded stream (nil when idle).
func (s *Session[T]) LiveEvents() []message.AcpEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.hasActive {
		return nil
	}
	return append([]message.AcpEvent(nil), s.liveEvents...)
}

// PublishQueueState re-emits the current queue_state, e.g. for a new viewer.
func (s *Session[T]) PublishQueueState() {
	s.mu.Lock()
	frame := s.queueFrameLocked(s.hasActive)
	s.mu.Unlock()
	s.publish(frame)
}

func (s *Session[T]) itemsLocked() []map[string]any {
	out := make([]map[string]any, 0, len(s.queue))
	for _, it := range s.queue {
		v := s.cfg.View(it)
		f := v.Frame()
		if mark := s.steerMarks[v.ID]; mark != SteerMarkNone {
			f["steer"] = string(mark)
		}
		out = append(out, f)
	}
	return out
}

func (s *Session[T]) queueFrameLocked(busy bool) sessionFrame {
	payload := s.snapshotLocked().QueueState()
	payload["busy"] = busy
	return s.frameLocked(EventQueueState, payload)
}

// Reserve the version while holding the same lock as the state mutation.
// Publishing may block or re-enter Snapshot, so it must happen after unlock.
// Receivers discard older versions; every control frame carries the full FIFO
// state, including its active item, so a skipped turn_begin loses no authority.
func (s *Session[T]) frameLocked(event string, payload map[string]any) sessionFrame {
	s.revision++
	payload["sessionGeneration"] = s.generation
	payload["revision"] = s.revision
	return sessionFrame{event: event, payload: payload}
}

func (s *Session[T]) publish(frame sessionFrame) {
	event, payload := frame.event, frame.payload
	if event == EventQueueState || event == EventTurnBegin {
		for k, v := range s.cfg.FrameExtra {
			if _, set := payload[k]; !set {
				payload[k] = v
			}
		}
	}
	s.cfg.Publish(event, payload)
}

func (s *Session[T]) pump() {
	defer s.pumpExit()
	var delay time.Duration
	for {
		s.transitionMu.Lock()
		s.mu.Lock()
		if len(s.queue) == 0 {
			s.mu.Unlock()
			s.transitionMu.Unlock()
			return
		}
		item := s.queue[0]
		// Avoid calling the Agent while this turn is still a waiter on disk.
		// Let cancellation, removal and reordering run between attempts.
		if err := s.persist(persistState[T]{revision: s.revision + 1, active: item, hasActive: true, pending: s.queue[1:]}); err != nil {
			if errors.Is(err, ErrQueueReplaced) {
				s.queue = nil
				s.mu.Unlock()
				s.transitionMu.Unlock()
				return
			}
			s.mu.Unlock()
			s.transitionMu.Unlock()
			delay = min(time.Second, max(25*time.Millisecond, delay*2))
			time.Sleep(delay)
			continue
		}
		delay = 0
		s.queue = s.queue[1:]
		s.active, s.hasActive = item, true
		s.cancelRequested = false
		s.liveEvents = nil
		delete(s.steerMarks, s.cfg.View(item).ID)
		ctx, cancel := context.WithCancelCause(context.Background())
		s.cancelFn, s.turnCtx = cancel, ctx
		queueFrame := s.queueFrameLocked(true)
		begin := s.snapshotLocked().QueueState()
		begin["item"] = s.cfg.View(item).Frame()
		beginFrame := s.frameLocked(EventTurnBegin, begin)
		s.mu.Unlock()
		s.transitionMu.Unlock()

		s.runTurn(ctx, func() { cancel(nil) }, item, queueFrame, beginFrame)
	}
}

func (s *Session[T]) runTurn(ctx context.Context, cancel context.CancelFunc, item T, queueFrame, beginFrame sessionFrame) {
	var interrupted bool
	var err error
	if s.cfg.BeforeTurn != nil {
		err = guardTurn(func() { s.cfg.BeforeTurn(item, ctx.Done()) })
	}
	s.publish(queueFrame)
	if s.cfg.TurnBeginExtra != nil {
		maps.Copy(beginFrame.payload, s.cfg.TurnBeginExtra(item))
	}
	s.publish(beginFrame)

	if err == nil {
		var execErr error
		if err = guardTurn(func() { interrupted, execErr = s.cfg.Execute(ctx, item) }); err == nil {
			err = execErr
		}
	}

	cancel()
	if s.cfg.AfterTurn != nil {
		if afterErr := guardTurn(func() { s.cfg.AfterTurn(item) }); err == nil {
			err = afterErr
		}
	}
	s.transitionMu.Lock()
	s.mu.Lock()
	var zero T
	s.active, s.hasActive = zero, false
	s.cancelFn, s.turnCtx = nil, nil
	s.liveEvents = nil
	clear(s.steerMarks)
	wasCancel := s.cancelRequested || interrupted
	s.cancelRequested = false
	if errors.Is(context.Cause(ctx), message.ErrExecutionLost) || errors.Is(err, message.ErrExecutionLost) {
		// Recovery needs the exact dispatched head and all its waiters. Drop
		// only the local snapshot and let a new observer take ownership.
		s.queue = nil
		s.persistMu.Lock()
		s.yieldClaim()
		s.persistMu.Unlock()
		s.mu.Unlock()
		s.transitionMu.Unlock()
		return
	}
	terminal := s.snapshotLocked().QueueState()
	terminal["item"] = s.cfg.View(item).Frame()
	terminal["interrupted"] = wasCancel
	terminalEvent := EventTurnDone
	if err != nil && !wasCancel {
		terminalEvent = EventError
		terminal["message"] = i18n.Message(i18n.EN, err)
	}
	terminalFrame := s.frameLocked(terminalEvent, terminal)
	terminalState := s.persistStateLocked()
	s.mu.Unlock()
	s.transitionMu.Unlock()

	s.finishPersist(terminalState)
	if err != nil && !wasCancel {
		if s.cfg.ErrorExtra != nil {
			maps.Copy(terminal, s.cfg.ErrorExtra(err))
		}
	}
	s.publish(terminalFrame)
}

// guardTurn turns a panic in surface code into a turn error: the pump runs on
// its own goroutine, so an unrecovered panic would end the whole process and
// leave every viewer without turn_done.
func guardTurn(fn func()) (err error) {
	defer func() {
		if r := recover(); r != nil {
			log.Error().Interface("panic", r).Bytes("stack", debug.Stack()).Msg("chat session turn panicked")
			err = errTurnPanicked
		}
	}()
	fn()
	return nil
}

// persistStateLocked captures the unfinished set at the current revision. Call
// it after frameLocked so each mutation has its own revision.
func (s *Session[T]) persistStateLocked() persistState[T] {
	return persistState[T]{revision: s.revision, active: s.active, hasActive: s.hasActive,
		pending: append([]T(nil), s.queue...)}
}

// A failed fence stops renewal. Retire only this local observer and leave
// the durable FIFO intact. An ordinary cancellation would reach the Agent
// even if a successor already owns the operation.
func (s *Session[T]) retireReplacedLocked(err error) {
	if errors.Is(err, ErrQueueReplaced) {
		s.queue = nil
		if s.cancelFn != nil {
			s.cancelFn(message.ErrExecutionLost)
		}
	}
}

// replacePendingLocked commits an edit before exposing it to the worker or
// readers. The caller reserves the matching queue frame before releasing mu.
func (s *Session[T]) replacePendingLocked(next []T) error {
	if err := s.persist(persistState[T]{revision: s.revision + 1, active: s.active, hasActive: s.hasActive, pending: next}); err != nil {
		s.retireReplacedLocked(err)
		return err
	}
	s.queue = next
	return nil
}

// CheckpointActive saves an immutable replacement for the current item
// before an irreversible operation. Later queue edits retain the checkpoint.
func (s *Session[T]) CheckpointActive(marked T) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.hasActive || s.cfg.View(marked).ID != s.cfg.View(s.active).ID {
		return ErrNotFound
	}
	if s.cancelRequested {
		return context.Canceled
	}
	state := persistState[T]{revision: s.revision + 1, active: marked, hasActive: true, pending: s.queue}
	if err := s.persist(state); err != nil {
		s.retireReplacedLocked(err)
		return err
	}
	s.active = marked
	s.revision++
	return nil
}

// persist hands st to Config.Persist unless a newer state was already stored.
func (s *Session[T]) persist(st persistState[T]) error {
	if s.cfg.Persist == nil {
		return nil
	}
	s.persistMu.Lock()
	defer s.persistMu.Unlock()
	if st.revision <= s.persistedRev {
		return nil
	}
	saveErr := s.persistClaimed(st)
	if errors.Is(saveErr, errTurnCapacity) {
		return saveErr
	}
	if errors.Is(saveErr, ErrQueueReplaced) {
		s.snapshotLost = true
		return saveErr
	}
	var conflict *apperr.Error
	if errors.As(saveErr, &conflict) && conflict.Status == http.StatusConflict {
		return conflict
	}
	if saveErr != nil {
		log.Warn().Err(saveErr).Msg("chat pending turns save failed")
		return ErrPendingSave
	}
	s.persistedRev = st.revision
	return nil
}

// An already executed turn cannot be rolled back. Retry its final snapshot
// briefly unless a newer edit supersedes it. On restart the durable started
// marker allows recovery to reconcile the saved answer.
func (s *Session[T]) finishPersist(st persistState[T]) {
	for attempt := range 3 {
		if attempt != 0 {
			time.Sleep(time.Duration(attempt) * 25 * time.Millisecond)
		}
		err := s.persist(st)
		if err == nil || errors.Is(err, ErrQueueReplaced) {
			if err != nil && st.hasActive {
				// A steer handback holds the transition gate through this write.
				s.mu.Lock()
				s.retireReplacedLocked(err)
				s.mu.Unlock()
			}
			return
		}
	}
	// No worker will try this terminal write again. Leave evidence for
	// periodic recovery unless a newer snapshot already replaced the head.
	s.persistMu.Lock()
	defer s.persistMu.Unlock()
	if !st.hasActive && s.persistedRev < st.revision && s.releaseClaim != nil {
		s.yieldClaim()
	}
}

// Called under persistMu. A fresh admission must read the durable FIFO.
func (s *Session[T]) yieldClaim() {
	if s.releaseClaim != nil {
		s.releaseClaim(false)
		s.releaseClaim = nil
	}
	s.snapshotLost = true
}

func (s *Session[T]) pumpExit() {
	s.mu.Lock()
	restart := s.hasActive || len(s.queue) > 0
	s.pumping = restart
	if !restart && s.cfg.ExpectSnapshot != nil {
		// Only an idle pump may forget a superseded snapshot. The next
		// admission still requires an empty FIFO in the same transaction.
		s.persistMu.Lock()
		if s.snapshotLost {
			s.cfg.ExpectSnapshot(nil)
			s.snapshotLost = false
		}
		s.persistMu.Unlock()
	}
	s.mu.Unlock()
	if restart {
		// Items arrived while the last turn was finishing.
		go s.pump()
		return
	}
	if s.cfg.OnIdle != nil {
		s.cfg.OnIdle()
	}
}
