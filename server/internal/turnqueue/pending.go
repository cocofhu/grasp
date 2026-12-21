package turnqueue

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sort"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/internal/database"
	turnqueueschema "github.com/cocofhu/grasp/internal/turnqueue/schema"
)

// PendingTurn is one stored unfinished turn of a session.
type PendingTurn struct {
	RequestID, Digest string
	ID                string
	Started           bool
	standaloneSteer   bool
	Payload           []byte
	// EnqueuedAt is when the turn was first stored; rewrites keep it.
	EnqueuedAt time.Time
}

// PendingStore keeps each session's unfinished turns in the database so a
// restarted server can restore them. A nil store, or one without a database,
// stores nothing.
type PendingStore struct {
	edits     *editRouter
	expected  []PendingTurn
	joined    *joinedReceipt
	fenced    bool
	db        *gorm.DB
	onDiscard func(context.Context, string, []string) error
}

// NewPendingStore wraps db.
func NewPendingStore(db *gorm.DB) *PendingStore {
	return &PendingStore{db: db, edits: &editRouter{}}
}

// ErrQueueReplaced signals that another process has advanced the stored FIFO.
var ErrQueueReplaced = errors.New("durable queue changed in another controller")

// Fenced makes a private, serialized writer for one FIFO. A recovered worker
// must present the snapshot it read, even for the first activation.
func (p *PendingStore) Fenced() *PendingStore {
	if !p.enabled() {
		return nil
	}
	return &PendingStore{db: p.db, edits: p.edits, onDiscard: p.onDiscard, fenced: true}
}

func (p *PendingStore) Expect(items []PendingTurn) {
	if p != nil {
		p.expected = items
		p.joined = nil
	}
}

// WithDiscard returns a store that settles removed waiters in the same
// transaction as the FIFO edit. Active turns settle through their worker.
func (p *PendingStore) WithDiscard(fn func(context.Context, string, []string) error) *PendingStore {
	return &PendingStore{db: p.db, edits: p.edits, onDiscard: fn}
}

// ClearPolicy decides which removed turns need settlement. Returning an
// error vetoes the entire edit before any turn or transcript is changed.
type ClearPolicy func(started bool, payload []byte) (settle bool, err error)

func (p *PendingStore) discardWaiters(ctx context.Context, key string, before []turnqueueschema.ChatPendingTurn, after []PendingTurn, policy ClearPolicy) error {
	if p.onDiscard == nil && policy == nil || len(before) == 0 {
		return nil
	}
	kept := make(map[string]bool, len(after))
	for _, turn := range after {
		kept[turn.ID] = true
	}
	var removed []string
	for _, row := range before {
		if kept[row.ID] {
			continue
		}
		settle := !row.Started
		if policy != nil {
			var err error
			settle, err = policy(row.Started, row.Payload)
			if err != nil {
				return err
			}
		}
		if settle {
			removed = append(removed, row.ID)
		}
	}
	if len(removed) == 0 || p.onDiscard == nil {
		return nil
	}
	return p.onDiscard(ctx, key, removed)
}

func (p *PendingStore) enabled() bool { return p != nil && p.db != nil }

// SaveFirst joins the caller's session creation transaction. The first
// receipt and FIFO snapshot become visible with their new conversation.
func (p *PendingStore) SaveFirst(ctx context.Context, key string, first PendingTurn) error {
	if !p.enabled() {
		return ErrPendingSave
	}
	db := database.NewHandle(p.db).For(ctx).WithContext(ctx)
	return NewPendingStore(db).Save(key, []PendingTurn{first})
}

// Save replaces the stored turns of one session with turns, in order.
func (p *PendingStore) Save(key string, turns []PendingTurn) error {
	return p.save(key, turns, nil, nil)
}

// Clear drops a queue without a live worker. The owner can identify activated
// turns that never reached the agent and settle them like ordinary waiters.
func (p *PendingStore) Clear(key string, policy ClearPolicy) error {
	return p.ClearIf(key, policy, nil)
}

// ClearIf locks and verifies the owning session in the queue transaction.
// Acquire the session lock before the FIFO lock, as transcript writers do.
func (p *PendingStore) ClearIf(key string, policy ClearPolicy, guard func(context.Context) error) error {
	return p.save(key, nil, policy, guard)
}

func lockQueueEdit(tx *gorm.DB, key string, guard func(context.Context) error) error {
	if guard != nil {
		if err := guard(database.WithTx(tx.Statement.Context, tx)); err != nil {
			return err
		}
	}
	// PostgreSQL cannot row-lock an empty FIFO. Serialize all editors
	// before reading, including the first enqueue and a concurrent clear.
	if tx.Name() == string(config.DatabaseDriverPostgres) {
		if err := tx.Exec("SELECT pg_advisory_xact_lock(hashtext('grasp.turnqueue'), hashtext(?))", key).Error; err != nil {
			return err
		}
	}
	return nil
}

func (p *PendingStore) save(key string, turns []PendingTurn, policy ClearPolicy, guard func(context.Context) error) error {
	if !p.enabled() {
		return nil
	}
	fields := []string{"id", "created_at", "started"}
	if policy != nil || p.fenced {
		fields = append(fields, "payload")
	}
	var staged bool
	err := p.db.Transaction(func(tx *gorm.DB) error {
		if err := lockQueueEdit(tx, key, guard); err != nil {
			return err
		}
		var existing []turnqueueschema.ChatPendingTurn
		query := tx.Select(fields).Where("session_id = ?", key)
		if policy != nil || p.fenced {
			query = query.Order("position asc").Clauses(clause.Locking{Strength: "UPDATE"})
		}
		if err := query.Find(&existing).Error; err != nil {
			return err
		}
		if p.fenced {
			if !samePending(existing, p.expected) {
				return ErrQueueReplaced
			}
			// A dispatch checkpoint can validate ownership without changing
			// the payload. Avoid rewriting the entire FIFO in this case.
			if samePending(existing, turns) {
				return nil
			}
		}
		if err := p.applyQueueEdit(tx, key, existing, turns, policy); err != nil {
			return err
		}
		staged = true
		return nil
	})
	// A failed COMMIT acknowledgement can follow a successful write. The
	// session still serializes edits, so verify this exact snapshot before
	// deciding whether a caller must retry.
	if err != nil && staged && p.matches(key, turns) {
		err = nil
	}
	if err == nil && p.fenced {
		p.Expect(turns)
	}
	return err
}

// Settle discarded inputs and update the FIFO in the same transaction.
func (p *PendingStore) applyQueueEdit(tx *gorm.DB, key string, existing []turnqueueschema.ChatPendingTurn, turns []PendingTurn, policy ClearPolicy) error {
	// A newer queue revision can win the race with finishPersist. Every
	// revision that removes the accepted steer must commit its outcome too.
	if p.joined != nil {
		if err := p.joined.flush(tx, key); err != nil {
			return err
		}
	}
	if err := p.discardWaiters(database.WithTx(tx.Statement.Context, tx), key, existing, turns, policy); err != nil {
		return err
	}
	// A policy-based clear must not delete a concurrent admission when
	// the locking read found no rows. Confirm the queue really is empty
	// before acknowledging cancellation or committing transcript changes.
	if policy == nil || len(existing) != 0 {
		if err := replacePendingTurns(tx, key, existing, turns); err != nil {
			return err
		}
	}
	if policy != nil && !NewPendingStore(tx).matches(key, nil) {
		return ErrPendingSave
	}
	return nil
}

// replacePendingTurns preserves enqueue times and creates receipts only for
// new requests. Both writes belong to the caller's queue transaction.
func replacePendingTurns(tx *gorm.DB, key string, existing []turnqueueschema.ChatPendingTurn, turns []PendingTurn) error {
	enqueued := make(map[string]time.Time, len(existing))
	for _, row := range existing {
		enqueued[row.ID] = row.CreatedAt
	}
	if err := tx.Where("session_id = ?", key).
		Delete(&turnqueueschema.ChatPendingTurn{}).Error; err != nil {
		return err
	}
	if len(turns) == 0 {
		return nil
	}
	now := time.Now()
	rows := make([]turnqueueschema.ChatPendingTurn, 0, len(turns))
	for i, t := range turns {
		at, ok := enqueued[t.ID]
		if !ok {
			at = now
			if t.RequestID != "" {
				// Insert before replacing the FIFO, in this same transaction.
				receipt := turnqueueschema.ChatReceipt{SessionID: key, RequestID: t.RequestID, TurnID: t.ID, Digest: t.Digest}
				if err := tx.Create(&receipt).Error; err != nil {
					return err
				}
			}
		}
		rows = append(rows, turnqueueschema.ChatPendingTurn{ID: t.ID, SessionID: key,
			Position: i, Started: t.Started, Payload: t.Payload, CreatedAt: at})
	}
	if err := tx.Create(&rows).Error; err != nil {
		return err
	}
	return recordStandaloneSteer(tx, key, existing, turns[0])
}

func (p *PendingStore) matches(key string, turns []PendingTurn) bool {
	var rows []turnqueueschema.ChatPendingTurn
	err := p.db.Where("session_id = ?", key).Order("position asc").Find(&rows).Error
	return err == nil && samePending(rows, turns)
}
func samePending(rows []turnqueueschema.ChatPendingTurn, turns []PendingTurn) bool {
	if len(rows) != len(turns) {
		return false
	}
	for i, row := range rows {
		expected := turns[i]
		if row.ID != expected.ID || row.Started != expected.Started || !bytes.Equal(row.Payload, expected.Payload) {
			return false
		}
	}
	return true
}

// WaitingSessions finds queues with no active head without loading the
// payloads of ongoing conversations on every recovery tick.
func (p *PendingStore) WaitingSessions() ([]string, error) {
	if !p.enabled() {
		return nil, nil
	}
	var keys []string
	err := p.db.Model(&turnqueueschema.ChatPendingTurn{}).
		Where("position = ? AND started = ?", 0, false).Pluck("session_id", &keys).Error
	return keys, err
}

func pendingTurn(row turnqueueschema.ChatPendingTurn) PendingTurn {
	return PendingTurn{ID: row.ID, Started: row.Started, Payload: row.Payload, EnqueuedAt: row.CreatedAt}
}

// ReadQueue reads a single FIFO in delivery order without claiming it.
// A watcher can omit the payload until the order or active turn changes.
func (p *PendingStore) ReadQueue(ctx context.Context, key string, withPayload bool) ([]PendingTurn, error) {
	if !p.enabled() {
		return nil, nil
	}
	db := database.NewHandle(p.db).For(ctx).WithContext(ctx)
	if !withPayload {
		db = db.Select("id", "started")
	}
	var rows []turnqueueschema.ChatPendingTurn
	if err := db.Where("session_id = ?", key).Order("position asc").Find(&rows).Error; err != nil {
		return nil, err
	}
	turns := make([]PendingTurn, len(rows))
	for i, row := range rows {
		turns[i] = pendingTurn(row)
	}
	return turns, nil
}

// PendingSessions lists queues by age without reading any external payload.
// A failed payload read belongs to just one session and must not fail discovery.
func (p *PendingStore) PendingSessions() ([]string, error) {
	if !p.enabled() {
		return nil, nil
	}
	var rows []turnqueueschema.ChatPendingTurn
	err := p.db.Select("session_id").Group("session_id").
		Order("MIN(created_at) ASC, session_id ASC").Find(&rows).Error
	if err != nil {
		return nil, err
	}
	keys := make([]string, len(rows))
	for i := range rows {
		keys[i] = rows[i].SessionID
	}
	return keys, nil
}

// Load returns every stored session in FIFO order, and the
// session keys ordered by their oldest turn.
func (p *PendingStore) Load() (map[string][]PendingTurn, []string, error) {
	if !p.enabled() {
		return nil, nil, nil
	}
	var rows []turnqueueschema.ChatPendingTurn
	if err := p.db.Order("session_id asc, position asc").Find(&rows).Error; err != nil {
		return nil, nil, err
	}
	out := map[string][]PendingTurn{}
	first := map[string]time.Time{}
	for _, row := range rows {
		out[row.SessionID] = append(out[row.SessionID], pendingTurn(row))
		if at, ok := first[row.SessionID]; !ok || row.CreatedAt.Before(at) {
			first[row.SessionID] = row.CreatedAt
		}
	}
	keys := make([]string, 0, len(out))
	for k := range out {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if !first[keys[i]].Equal(first[keys[j]]) {
			return first[keys[i]].Before(first[keys[j]])
		}
		return keys[i] < keys[j]
	})
	return out, keys, nil
}

type guardedInput interface {
	AdmissionGuard() func(context.Context) error
}

// A replacement worker may still be waiting to reconnect to a turn
// dispatched by the previous controller. Preserve that activation on disk.
type resumingInput interface {
	ResumingTurn() bool
}

func isResuming(item any) bool {
	r, ok := item.(resumingInput)
	return ok && r.ResumingTurn()
}

// Persister builds complete FIFO snapshots. A failed encoding must never
// replace the durable queue with a partial list.
func Persister[T any](p *PendingStore, key string, id func(T) string) func(T, bool, []T) error {
	if !p.enabled() {
		return nil
	}
	return func(active T, hasActive bool, pending []T) error {
		turns := make([]PendingTurn, 0, len(pending)+1)
		add := func(item T, started bool) error {
			payload, err := json.Marshal(item)
			if err != nil {
				return err
			}
			entry := PendingTurn{ID: id(item), Started: started, Payload: payload}
			if keyed, ok := any(item).(KeyedInput); ok {
				entry.RequestID, entry.Digest = keyed.ReceiptKey()
			}
			if steer, ok := any(item).(interface{ StartsInlineSteer() bool }); ok && started {
				entry.standaloneSteer = steer.StartsInlineSteer()
			}
			turns = append(turns, entry)
			return nil
		}
		if hasActive {
			if err := add(active, true); err != nil {
				return err
			}
		}
		for _, item := range pending {
			if err := add(item, isResuming(item)); err != nil {
				return err
			}
		}
		// Enqueue appends a single waiter. Check its owner in the admission
		// transaction only, never on activation, cancellation or replay.
		var guard func(context.Context) error
		if p.fenced && len(pending) > 0 {
			last := pending[len(pending)-1]
			if item, ok := any(last).(guardedInput); ok && !slices.ContainsFunc(p.expected, func(t PendingTurn) bool { return t.ID == id(last) }) {
				guard = item.AdmissionGuard()
			}
		}
		return p.save(key, turns, nil, guard)
	}
}

// HasPending checks for an unfinished turn without modifying a newer incarnation.
func (p *PendingStore) HasPending(key string) (bool, error) {
	return p.HasAnyPending([]string{key})
}

// Depth is the queue summary shown in conversation lists and details.
type Depth struct {
	Busy    bool
	Waiting int
}

// Depths reads all requested queues together without loading prompt payloads.
func (p *PendingStore) Depths(ctx context.Context, keys []string) (map[string]Depth, error) {
	if len(keys) == 0 || !p.enabled() {
		return nil, nil
	}
	var rows []turnqueueschema.ChatPendingTurn
	if err := database.NewHandle(p.db).For(ctx).WithContext(ctx).Select("session_id", "started").
		Where("session_id IN ?", keys).Find(&rows).Error; err != nil {
		return nil, err
	}
	depths := make(map[string]Depth)
	for _, row := range rows {
		d := depths[row.SessionID]
		if row.Started {
			d.Busy = true
		} else {
			d.Waiting++
		}
		depths[row.SessionID] = d
	}
	return depths, nil
}

// StartedByID reads only the requested FIFO entries, including those driven
// by another controller. A present false value means the turn is waiting.
func (p *PendingStore) StartedByID(ctx context.Context, key string, ids []string) (map[string]bool, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	if !p.enabled() {
		return nil, errors.New("pending queue store unavailable")
	}
	var rows []turnqueueschema.ChatPendingTurn
	if err := p.db.WithContext(ctx).Select("id", "started").
		Where("session_id = ? AND id IN ?", key, ids).Find(&rows).Error; err != nil {
		return nil, err
	}
	started := make(map[string]bool, len(rows))
	for _, row := range rows {
		started[row.ID] = row.Started
	}
	return started, nil
}

// HasAnyPending includes turns admitted by other controllers.
func (p *PendingStore) HasAnyPending(keys []string) (bool, error) {
	if !p.enabled() || len(keys) == 0 {
		return false, nil
	}
	var n int64
	err := p.db.Model(&turnqueueschema.ChatPendingTurn{}).Where("session_id IN ?", keys).Count(&n).Error
	return n > 0, err
}

// StillOwnsTurn checks whether an observer should keep reconnecting. A
// subsequent write must still lock and verify the claim in its transaction.
func (p *PendingStore) StillOwnsTurn(sessionID, turnID, claim string) (bool, error) {
	if !p.enabled() {
		return false, nil
	}
	return ownsTurn(p.db, sessionID, turnID, claim)
}

// OwnsTurn locks the activation token in the transaction settling the transcript.
func OwnsTurn(tx *gorm.DB, sessionID, turnID, claim string) (bool, error) {
	return ownsTurn(tx.Clauses(clause.Locking{Strength: "UPDATE"}), sessionID, turnID, claim)
}

func ownsTurn(tx *gorm.DB, sessionID, turnID, claim string) (bool, error) {
	var pending turnqueueschema.ChatPendingTurn
	err := tx.Select("payload").Where("session_id = ? AND id = ? AND started = ?", sessionID, turnID, true).Take(&pending).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var saved struct{ Claim string }
	if err := json.Unmarshal(pending.Payload, &saved); err != nil {
		return false, err
	}
	return saved.Claim == claim, nil
}
