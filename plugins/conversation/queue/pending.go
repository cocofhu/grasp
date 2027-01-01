package turnqueue

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"sort"
	"sync/atomic"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	turnqueueschema "github.com/cocofhu/grasp/plugins/conversation/queue/schema"
	"github.com/cocofhu/grasp/plugins/storage/database"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
)

// PendingTurn is one stored unfinished turn of a session.
type PendingTurn struct {
	RequestID, Digest string
	ID                string
	Started           bool
	PayloadRef        string
	admission         guardedInput
	standaloneSteer   bool
	Payload           []byte
	// EnqueuedAt is when the turn was first stored; rewrites keep it.
	EnqueuedAt time.Time
}

// PendingStore keeps each session's unfinished turns in the database so a
// restarted server can restore them. A nil store, or one without a database,
// stores nothing.
type PendingStore struct {
	lockCapacity func(*gorm.DB) (int, error)
	wake         Wakeups
	deltas       DeltaStore
	owner        atomic.Pointer[executionToken]
	edits        *editRouter
	expected     []PendingTurn
	joined       *joinedReceipt
	fenced       bool
	db           *gorm.DB
	onDiscard    func(context.Context, string, []string) error
	onJoined     func(context.Context, string, []string) error
}

// NewPendingStore wraps db without admission control. Server queues use OpenPendingStore.
func NewPendingStore(db *gorm.DB) *PendingStore {
	return &PendingStore{
		db: db, edits: &editRouter{},
		lockCapacity: func(*gorm.DB) (int, error) { return 0, nil },
	}
}

// ErrQueueReplaced signals that another process has advanced the stored FIFO.
var ErrQueueReplaced = errors.New("durable queue changed in another controller")

// Fenced makes a private, serialized writer for one FIFO. A recovered worker
// must present the snapshot it read, even for the first activation.
func (p *PendingStore) Fenced() *PendingStore {
	if !p.enabled() {
		return nil
	}
	writer := p.writer()
	writer.fenced = true
	return writer
}

func (p *PendingStore) writer() *PendingStore {
	return &PendingStore{db: p.db, edits: p.edits, wake: p.wake, deltas: p.deltas, lockCapacity: p.lockCapacity, onDiscard: p.onDiscard, onJoined: p.onJoined}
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
	writer := p.writer()
	writer.onDiscard = fn
	return writer
}

// WithJoined removes drafts absorbed by an active turn without releasing
// attachments referenced by that turn's event log.
func (p *PendingStore) WithJoined(fn func(context.Context, string, []string) error) *PendingStore {
	writer := p.writer()
	writer.onJoined = fn
	return writer
}

// ClearPolicy decides which removed turns need settlement. Returning an
// error vetoes the entire edit before any turn or transcript is changed.
type ClearPolicy func(started bool, payload []byte) (settle bool, err error)

func (p *PendingStore) discardWaiters(ctx context.Context, key string, before []turnqueueschema.ChatPendingTurn, after []PendingTurn, policy ClearPolicy) error {
	if p.onDiscard == nil && p.onJoined == nil && policy == nil || len(before) == 0 {
		return nil
	}
	kept := make(map[string]bool, len(after))
	for _, turn := range after {
		kept[turn.ID] = true
	}
	var removed, joined []string
	for _, row := range before {
		if kept[row.ID] {
			continue
		}
		settle := !row.Started
		if row.Started && policy == nil {
			// A recovered cancellation can retire a preparing head before
			// the worker has ever published its admitted input.
			var head struct{ Preparing, CancelOnResume bool }
			settle = json.Unmarshal(row.Payload, &head) == nil && head.Preparing && head.CancelOnResume
		}
		if policy != nil {
			var err error
			settle, err = policy(row.Started, row.Payload)
			if err != nil {
				return err
			}
		}
		if settle {
			// A delivered or unconfirmed steer cannot become a separate turn.
			var marker struct{ SteerTargetID string }
			if json.Unmarshal(row.Payload, &marker) == nil && marker.SteerTargetID != "" {
				joined = append(joined, row.ID)
				continue
			}
			removed = append(removed, row.ID)
		}
	}
	if len(joined) != 0 && p.onJoined != nil {
		if err := p.onJoined(ctx, key, joined); err != nil {
			return err
		}
	}
	if len(removed) == 0 || p.onDiscard == nil {
		return nil
	}
	return p.onDiscard(ctx, key, removed)
}

func (p *PendingStore) enabled() bool { return p != nil && p.db != nil }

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
	// InnoDB cannot serialize an empty queue with a range lock: concurrent
	// first inserts for unrelated sessions can lock the same index gap.
	// Create or exclusively lock a single, durable row per session instead.
	if tx.Name() == string(config.DatabaseDriverMySQL) {
		return tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&turnqueueschema.ChatExecution{SessionID: key}).Error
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
	ctx, snapshot, err := p.prepareEdit(key, turns)
	if err != nil {
		return err
	}
	var epoch int64
	var staged bool
	options := &sql.TxOptions{}
	if p.db.Name() == string(config.DatabaseDriverMySQL) {
		options.Isolation = sql.LevelReadCommitted
	}
	err = p.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		existing, err := lockAndReadQueue(tx, key, guard)
		if err != nil {
			return err
		}
		if !restorePrepared(existing, snapshot) {
			return snapshotConflict(existing, p.expected, turns)
		}
		if p.fenced && !samePending(existing, p.expected) {
			return snapshotConflict(existing, p.expected, turns)
		}
		epoch, err = p.transitionExecution(tx, key, existing, turns, p.fenced && policy != nil && len(turns) == 0)
		if err != nil {
			return err
		}
		if p.fenced && samePending(existing, turns) {
			return nil
		}
		if err := p.applyQueueEdit(tx, key, existing, turns, policy); err != nil {
			return err
		}
		staged = true
		return nil
	}, options)
	// A failed COMMIT acknowledgement can follow a successful write. The
	// session still serializes edits, so verify this exact snapshot before
	// deciding whether a caller must retry.
	if err != nil && staged {
		err = p.verifyCommit(key, turns, err)
	}
	if err == nil || errors.Is(err, errCommitUnverified) {
		if epoch > 0 {
			p.owner.Store(&executionToken{key: key, claim: claimOf(turns[0].Payload), epoch: epoch})
		} else if err == nil {
			p.owner.Store(nil)
		}
	}
	if err == nil && staged && p.wake != nil {
		p.wake.Notify(key)
	}
	if err == nil && p.fenced {
		p.Expect(turns)
	}
	return err
}

// Acquire the session edit lock before reading the FIFO. Keep payloads as
// references to avoid object storage requests inside the transaction.
func lockAndReadQueue(tx *gorm.DB, key string, guard func(context.Context) error) ([]turnqueueschema.ChatPendingTurn, error) {
	if err := lockQueueEdit(tx, key, guard); err != nil {
		return nil, err
	}
	const fields = "id, position, started, activation_claim, activation_digest, payload AS payload_ref"
	var existing []turnqueueschema.ChatPendingTurn
	query := tx.Select(fields).Where("session_id = ?", key).Order("position asc")
	// The MySQL anchor already holds the FIFO. Locking an empty
	// secondary-index range could reintroduce gap locks when this save
	// participates in a transaction at the default isolation level.
	if tx.Name() != string(config.DatabaseDriverMySQL) {
		query = query.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	if err := query.Find(&existing).Error; err != nil {
		return nil, err
	}
	return existing, nil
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
		if err := syncPendingTurns(tx, key, existing, turns); err != nil {
			return err
		}
	}
	if policy != nil && !NewPendingStore(tx).matches(key, nil) {
		return ErrPendingSave
	}
	return nil
}

var errCommitUnverified = errors.New("could not verify queue commit")

// The disconnect that lost COMMIT can also prevent its first verification.
// Retry only the read. Never replay a transaction with an unknown outcome.
func (p *PendingStore) verifyCommit(key string, turns []PendingTurn, commitErr error) error {
	var readErr error
	for attempt := range 3 {
		if attempt > 0 {
			time.Sleep(time.Duration(attempt) * 25 * time.Millisecond)
		}
		var match bool
		match, readErr = p.compareSnapshot(key, turns)
		if readErr == nil {
			if match {
				return nil
			}
			return commitErr
		}
	}
	return errors.Join(errCommitUnverified, commitErr, readErr)
}

// CheckExpected compares a waiting worker's exact snapshot under its persist lock.
func (p *PendingStore) CheckExpected(key string) (bool, error) {
	return p.compareSnapshot(key, p.expected)
}

func (p *PendingStore) matches(key string, turns []PendingTurn) bool {
	match, err := p.compareSnapshot(key, turns)
	return err == nil && match
}

func (p *PendingStore) compareSnapshot(key string, turns []PendingTurn) (bool, error) {
	var rows []turnqueueschema.ChatPendingTurn
	err := p.db.Where("session_id = ?", key).Order("position asc").Find(&rows).Error
	return samePending(rows, turns), err
}

func samePending(rows []turnqueueschema.ChatPendingTurn, turns []PendingTurn) bool {
	if len(rows) != len(turns) {
		return false
	}
	for i, row := range rows {
		expected := turns[i]
		if row.Position != i || row.ID != expected.ID || row.Started != expected.Started || !bytes.Equal(row.Payload, expected.Payload) {
			return false
		}
	}
	return true
}

// Check the execution anchor by session key for each candidate head.
// A held waiter has no lease and must not be rediscovered as runnable.
func (p *PendingStore) runnableHeads() *gorm.DB {
	held := p.db.Model(&turnqueueschema.ChatExecution{}).Select("1").
		Where("session_id = chat_pending_turns.session_id AND review_id <> ?", "")
	return p.db.Model(&turnqueueschema.ChatPendingTurn{}).Where("NOT EXISTS (?)", held)
}

// WaitingSessions finds queues with no active head without loading the
// payloads of ongoing conversations on every recovery tick.
func (p *PendingStore) WaitingSessions() ([]string, error) {
	if !p.enabled() {
		return nil, nil
	}
	var keys []string
	err := p.runnableHeads().Where("position = ? AND started = ?", 0, false).Pluck("session_id", &keys).Error
	return keys, err
}

func pendingTurn(row turnqueueschema.ChatPendingTurn) PendingTurn {
	return PendingTurn{ID: row.ID, Started: row.Started, Payload: row.Payload, EnqueuedAt: row.CreatedAt}
}

// ReadQueue reads a single FIFO in delivery order without claiming it.
// A watcher can omit external payloads until order, activity or a waiter’s content reference changes.
func (p *PendingStore) ReadQueue(ctx context.Context, key string, withPayload bool) ([]PendingTurn, error) {
	if !p.enabled() {
		return nil, nil
	}
	db := database.NewHandle(p.db).For(ctx).WithContext(ctx)
	db = db.Select("id, position, started, created_at, payload AS payload_ref")
	var rows []turnqueueschema.ChatPendingTurn
	if err := db.Where("session_id = ?", key).Order("position asc").Find(&rows).Error; err != nil {
		return nil, err
	}
	turns := make([]PendingTurn, len(rows))
	for i, row := range rows {
		if row.Position != i {
			return nil, errors.New("invalid stored queue order")
		}
		turns[i] = pendingTurn(row)
		turns[i].PayloadRef = row.PayloadRef
	}
	if withPayload && len(turns) > 0 {
		if err := p.loadPayloads(ctx, turns); err != nil {
			return nil, err
		}
	}
	return turns, nil
}

// PendingSessions lists queue heads once at startup, including active claims.
// A failed payload read belongs to just one session and must not fail discovery.
func (p *PendingStore) PendingSessions() ([]string, error) {
	if !p.enabled() {
		return nil, nil
	}
	var rows []turnqueueschema.ChatPendingTurn
	err := p.runnableHeads().Select("session_id").Where("position = ?", 0).
		Order("created_at ASC, session_id ASC").Find(&rows).Error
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
	AdmissionFields() (string, []any)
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

// Enqueue appends one waiter. Only a new tail needs to stage its fields
// and check its owner in the FIFO transaction. Edits and replay reuse rows.
func bindTailAdmission[T any](p *PendingStore, pending []T, turns []PendingTurn) func(context.Context) error {
	if !p.fenced || len(pending) == 0 {
		return nil
	}
	item, ok := any(pending[len(pending)-1]).(guardedInput)
	if !ok {
		return nil
	}
	tail := &turns[len(turns)-1]
	if slices.ContainsFunc(p.expected, func(t PendingTurn) bool { return t.ID == tail.ID }) {
		return nil
	}
	guard := item.AdmissionGuard()
	if guard != nil {
		tail.admission = item
	}
	return guard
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
		guard := bindTailAdmission(p, pending, turns)
		return p.save(key, turns, nil, guard)
	}
}

// HasPending checks for an unfinished turn without modifying a newer incarnation.
func (p *PendingStore) HasPending(key string) (bool, error) {
	return p.HasAnyPending([]string{key})
}

// Depth is the queue summary shown in conversation lists and details.
type Depth struct {
	Steerable bool
	Busy      bool
	Waiting   int
}

// StartedSessionIDs supplies a parenthesized subquery for sessions with a
// started turn. The caller can count matching sessions without loading a FIFO.
func (p *PendingStore) StartedSessionIDs(ctx context.Context) clause.Expression {
	if !p.enabled() {
		return gorm.Expr("(SELECT NULL AS session_id WHERE 1 = 0)")
	}
	query := database.NewHandle(p.db).For(ctx).WithContext(ctx).
		Model(&turnqueueschema.ChatPendingTurn{}).Select("session_id").Where("started = ?", true)
	return gorm.Expr("(?)", query)
}

// Depths reads all requested queues together without loading prompt payloads.
func (p *PendingStore) Depths(ctx context.Context, keys []string) (map[string]Depth, error) {
	if len(keys) == 0 || !p.enabled() {
		return nil, nil
	}
	var rows []turnqueueschema.ChatPendingTurn
	db := database.NewHandle(p.db).For(ctx).WithContext(ctx)
	if err := db.Select("session_id", "id", "started").
		Where("session_id IN ?", keys).Find(&rows).Error; err != nil {
		return nil, err
	}
	depths := make(map[string]Depth)
	active := make(map[string]string)
	for _, row := range rows {
		d := depths[row.SessionID]
		if row.Started {
			d.Busy = true
			active[row.SessionID] = row.ID
		} else {
			d.Waiting++
		}
		depths[row.SessionID] = d
	}
	if len(active) > 0 {
		if err := readTurnControls(db, active, depths); err != nil {
			return nil, err
		}
	}
	return depths, nil
}

// Batch the small phase frames only. A peer must not infer readiness from
// its local connections or read the output of every running conversation.
func readTurnControls(db *gorm.DB, active map[string]string, depths map[string]Depth) error {
	keys := make([]string, 0, len(active))
	for key := range active {
		keys = append(keys, key)
	}
	var frames []turnqueueschema.ChatStreamFrame
	if err := db.Select("session_id", "body").Where("session_id IN ? AND kind = ?", keys, KeepPhase).
		Order(clause.OrderByColumn{Column: clause.Column{Name: "cursor"}}).Find(&frames).Error; err != nil {
		return err
	}
	latest := make(map[string]Event)
	for _, f := range frames {
		var ev Event
		if err := json.Unmarshal(f.Body, &ev); err != nil {
			return err
		}
		latest[f.SessionID] = ev
	}
	if len(latest) == 0 {
		return nil
	}
	var owners []turnqueueschema.ChatExecution
	if err := db.Select("session_id", "turn_id", "epoch").
		Where("session_id IN ? AND claim IS NOT NULL AND expires_at > "+clockMillis(db), keys).Find(&owners).Error; err != nil {
		return err
	}
	for _, owner := range owners {
		key := owner.SessionID
		ev := latest[key]
		if active[key] == owner.TurnID && ev.TurnID == owner.TurnID && ev.Epoch == owner.Epoch {
			d := depths[key]
			d.Steerable, _ = ev.Payload["steerable"].(bool)
			depths[key] = d
		}
	}
	return nil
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
	if !p.enabled() {
		return false, nil
	}
	return HasAnyPending(p.db, keys)
}

// HasAnyPending checks a caller's transaction without opening a second queue
// or escaping the locks held by a workspace or session removal.
func HasAnyPending(db *gorm.DB, keys []string) (bool, error) {
	if db == nil || len(keys) == 0 {
		return false, nil
	}
	var n int64
	err := db.Model(&turnqueueschema.ChatPendingTurn{}).Where("session_id IN ?", keys).Count(&n).Error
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
	err := verifyActivation(tx, sessionID, turnID, claim, false)
	if errors.Is(err, ErrQueueReplaced) {
		return false, nil
	}
	return err == nil, err
}

func ownsTurn(tx *gorm.DB, sessionID, turnID, claim string) (bool, error) {
	saved, err := readActiveClaim(tx, sessionID, turnID)
	if errors.Is(err, ErrQueueReplaced) {
		return false, nil
	}
	return err == nil && claim != "" && saved == claim, err
}
