package engine

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/engine/api"
	"github.com/cocofhu/grasp/internal/models"
)

// Enforce one resident independently of the dispatcher's concurrency.
type quotaSession struct {
	*sessionExecutionFixture
	occupied         atomic.Bool
	opening, release chan struct{}
	failLookup       atomic.Bool
	failClose        atomic.Bool
	beforeReopen     func()
}

func (q *quotaSession) Open(ctx context.Context, in api.SessionSpec) (api.Session, error) {
	if !q.occupied.CompareAndSwap(false, true) {
		return nil, api.ErrSessionCapacity
	}
	if q.opening != nil {
		close(q.opening)
		<-q.release
	}
	return q.sessionExecutionFixture.Open(ctx, in)
}

func (q *quotaSession) ByRun(ctx context.Context, id string) (api.Session, error) {
	if q.failLookup.Swap(false) {
		return nil, errors.New("lookup unavailable")
	}
	s, err := q.sessionExecutionFixture.ByRun(ctx, id)
	if err != nil || s == nil {
		return nil, err
	}
	return q, nil
}

func (q *quotaSession) Get(ctx context.Context, id string) (api.Session, error) {
	if _, err := q.sessionExecutionFixture.Get(ctx, id); err != nil {
		return nil, err
	}
	if pause := q.beforeReopen; pause != nil {
		q.beforeReopen = nil
		pause()
	}
	return q, nil
}

func (q *quotaSession) Reopen(ctx context.Context) error {
	if q.opening != nil {
		close(q.opening)
		<-q.release
	}
	q.occupied.Store(true)
	return q.sessionExecutionFixture.Reopen(ctx)
}

func (q *quotaSession) Close(ctx context.Context) error {
	if q.failClose.Load() {
		return errors.New("cleanup write unavailable")
	}
	q.occupied.Store(false)
	return q.sessionExecutionFixture.Close(ctx)
}

func TestSessionCloseRetriesOnline(t *testing.T) {
	db, run, s := sessionRecoveryFixture(t, models.InteractionClarify)
	q := &quotaSession{sessionExecutionFixture: s}
	e := recoveringEngine(db, s)
	e.Sessions = q
	driveRecoveredRun(t, e, run.ID)
	e.Start()
	defer e.Close()
	q.failClose.Store(true)
	requireStep(t, e.Cancel(run.ID))
	pending, _, err := e.SessionRecords.Read(t.Context(), run.ID)
	requireStep(t, err)
	if pending.Status != models.RunStatusCancelled || !pending.SessionFlow.CloseQueued || !q.occupied.Load() {
		t.Fatal("lost the close intent while the resident was still allocated")
	}
	if err := e.ResumeFrom(run.ID, "agent"); err == nil {
		t.Fatal("resumed before the previous resident was released")
	}
	q.failClose.Store(false)
	waitAdmissionUntil(t, func() bool {
		current, _, err := e.SessionRecords.Read(t.Context(), run.ID)
		return err == nil && !current.SessionFlow.CloseQueued && !q.occupied.Load()
	}, waitPollTimeout)
}

func TestSessionCancelBeforeBindingReleasesQuota(t *testing.T) {
	for _, restart := range []bool{false, true} {
		name := map[bool]string{false: "immediate", true: "restart"}[restart]
		t.Run(name, func(t *testing.T) { checkUnboundCancellation(t, restart) })
	}
}

func checkUnboundCancellation(t *testing.T, restart bool) {
	db, a, s := sessionRecoveryFixture(t, models.InteractionAuto)
	q := &quotaSession{sessionExecutionFixture: s}
	first := recoveringEngine(db, s)
	first.Sessions = q
	requireStep(t, db.Exec(`CREATE TRIGGER reject_binding BEFORE UPDATE ON runs
		WHEN NEW.session_id <> '' AND NEW.status = 'running'
		BEGIN SELECT RAISE(ABORT,'binding rejected'); END`).Error)
	err := first.sessionDriver().Drive(t.Context(), a.ID)
	if err == nil || !strings.Contains(err.Error(), "binding rejected") || !q.occupied.Load() {
		t.Fatalf("binding did not fail after allocation: %v", err)
	}
	q.failLookup.Store(restart)
	err = first.Cancel(a.ID)
	if (err != nil) != restart {
		t.Fatalf("unexpected cleanup result %v", err)
	}
	saved, _, err := first.SessionRecords.Read(t.Context(), a.ID)
	requireStep(t, err)
	if saved.Status != models.RunStatusCancelled || saved.SessionFlow.CloseQueued != restart || restart && saved.SessionID != "" {
		t.Fatalf("cancelled binding: %+v", saved.SessionFlow)
	}
	requireStep(t, db.Exec("DROP TRIGGER reject_binding").Error)
	b := &models.Run{ID: "next", Graph: a.Graph, Status: models.RunStatusQueued, ExecutionVersion: models.RunExecutionSession,
		SessionFlow: &models.RunSessionFlow{Owner: "alice", NodeID: "agent"}}
	requireStep(t, db.Create(b).Error)
	after := recoveringEngine(db, s)
	after.Sessions = q
	after.Start()
	defer after.Close()
	waitRunStatus(t, db, b.ID, string(models.RunStatusCompleted))
	waitAdmissionUntil(t, func() bool { return after.ActiveDrivers() == 0 }, waitPollTimeout)
	requireStep(t, after.recoverSessionCloses())
	saved, _, err = after.SessionRecords.Read(t.Context(), a.ID)
	requireStep(t, err)
	s.mu.Lock()
	defer s.mu.Unlock()
	if saved.SessionFlow.CloseQueued || saved.SessionID != s.ID() || s.closed != 1 || len(s.opens) != 2 || len(s.deliveries) != 1 || s.deliveries[0].RunID != b.ID {
		t.Fatalf("quota leaked or opened twice: closed=%d opens=%v deliveries=%v", s.closed, s.opens, s.deliveries)
	}
}

func TestSessionCancellationDuringOpen(t *testing.T) {
	db, run, s := sessionRecoveryFixture(t, models.InteractionAuto)
	e := recoveringEngine(db, s)
	q := &quotaSession{sessionExecutionFixture: s, opening: make(chan struct{}), release: make(chan struct{})}
	e.Sessions = q
	driven, cancelled := make(chan error, 1), make(chan error, 1)
	go func() { driven <- e.sessionDriver().Drive(t.Context(), run.ID) }()
	select {
	case <-q.opening:
	case <-time.After(waitPollTimeout):
		t.Fatal("session did not start opening")
	}
	go func() { cancelled <- e.Cancel(run.ID) }()
	waitRunStatus(t, db, run.ID, string(models.RunStatusCancelled))
	close(q.release)
	requireStep(t, <-driven)
	requireStep(t, <-cancelled)
	requireStep(t, e.recoverSessionCloses())
	if q.occupied.Load() || len(s.opens) != 1 || s.closed != 1 || len(s.deliveries) != 0 {
		t.Fatalf("late session: opens=%d closed=%d deliveries=%d", len(s.opens), s.closed, len(s.deliveries))
	}
}

func TestSessionCancellationFencesReopen(t *testing.T) {
	for _, phase := range []string{"before", "during"} {
		t.Run(phase, func(t *testing.T) {
			db, run, s := sessionRecoveryFixture(t, models.InteractionClarify)
			e := recoveringEngine(db, s)
			q := &quotaSession{sessionExecutionFixture: s}
			e.Sessions = q
			driveRecoveredRun(t, e, run.ID)
			requireStep(t, e.Cancel(run.ID))
			requireStep(t, e.ResumeFrom(run.ID, "agent"))
			requireStep(t, db.Model(run).Update("status", models.RunStatusRunning).Error)
			want := 0
			if phase == "before" {
				// The driver has already loaded the old visit and session.
				q.beforeReopen = func() { requireStep(t, e.Cancel(run.ID)) }
				driveRecoveredRun(t, e, run.ID)
			} else {
				want = 1
				q.opening, q.release = make(chan struct{}), make(chan struct{})
				driven, cancelled := make(chan error, 1), make(chan error, 1)
				go func() { driven <- e.sessionDriver().Drive(t.Context(), run.ID) }()
				select {
				case <-q.opening:
				case <-time.After(waitPollTimeout):
					t.Fatal("session did not reopen")
				}
				go func() { cancelled <- e.Cancel(run.ID) }()
				waitRunStatus(t, db, run.ID, string(models.RunStatusCancelled))
				close(q.release)
				requireStep(t, <-driven)
				requireStep(t, <-cancelled)
			}
			requireStep(t, e.recoverSessionCloses())
			saved, _, err := e.SessionRecords.Read(t.Context(), run.ID)
			requireStep(t, err)
			if saved.Status != models.RunStatusCancelled || saved.SessionFlow.CloseQueued || q.occupied.Load() || s.reopens != want || s.closed != 2 {
				t.Fatalf("status=%s pending=%t occupied=%t reopens=%d closes=%d", saved.Status, saved.SessionFlow.CloseQueued, q.occupied.Load(), s.reopens, s.closed)
			}
		})
	}
}

type interruptedStore struct {
	SessionRunRecords
	attempts  atomic.Int32
	failUntil int32
}

func (r *interruptedStore) RequeueInterrupted(ctx context.Context) error {
	if r.attempts.Add(1) <= r.failUntil {
		return errors.New("takeover unavailable")
	}
	return r.SessionRunRecords.RequeueInterrupted(ctx)
}

func TestSessionTakeoverRetriesBeforeAdmission(t *testing.T) {
	db, run, s := sessionRecoveryFixture(t, models.InteractionAuto)
	s.resultHook = func(context.Context, *api.TurnResult) error { return errors.New("driver interrupted") }
	if err := recoveringEngine(db, s).sessionDriver().Drive(t.Context(), run.ID); err == nil {
		t.Fatal("missing interruption")
	}
	s.resultHook = nil
	e := recoveringEngine(db, s)
	store := &interruptedStore{SessionRunRecords: e.SessionRecords, failUntil: 2}
	e.SessionRecords = store
	e.Start()
	defer e.Close()
	waitRunStatus(t, db, run.ID, string(models.RunStatusCompleted))
	waitAdmissionUntil(t, func() bool { return e.ActiveDrivers() == 0 }, waitPollTimeout)
	e.Start()
	s.mu.Lock()
	defer s.mu.Unlock()
	if store.attempts.Load() != 3 || len(s.opens) != 1 || len(s.deliveries) != 1 {
		t.Fatalf("takeover=%d opens=%d deliveries=%d", store.attempts.Load(), len(s.opens), len(s.deliveries))
	}
}

func TestSessionTakeoverBackoffStops(t *testing.T) {
	db, _, s := sessionRecoveryFixture(t, models.InteractionAuto)
	e := recoveringEngine(db, s)
	store := &interruptedStore{SessionRunRecords: e.SessionRecords, failUntil: 100}
	e.SessionRecords = store
	done := make(chan struct{})
	go func() { e.Start(); close(done) }()
	for i := 0; i < 100 && store.attempts.Load() == 0; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	e.Stop()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("startup ignored shutdown")
	}
	if store.attempts.Load() == 0 || len(s.opens) != 0 {
		t.Fatal("unexpected admission")
	}
}

func TestSessionCancelWithoutProviderKeepsIntent(t *testing.T) {
	db, run, s := sessionRecoveryFixture(t, models.InteractionAuto)
	e := recoveringEngine(db, s)
	e.Sessions = nil
	requireStep(t, e.Cancel(run.ID))
	requireStep(t, e.Cancel(run.ID))
	r, _, err := e.SessionRecords.Read(t.Context(), run.ID)
	requireStep(t, err)
	if r.Status != models.RunStatusCancelled || !r.SessionFlow.CloseQueued {
		t.Fatal("unavailable provider lost the cancellation intent")
	}
	restarted := recoveringEngine(db, s)
	requireStep(t, restarted.recoverSessionCloses())
	r, _, err = restarted.SessionRecords.Read(t.Context(), run.ID)
	requireStep(t, err)
	if r.SessionFlow.CloseQueued || len(s.opens) != 0 || s.closed != 0 {
		t.Fatal("cleanup must not create a session")
	}
}
