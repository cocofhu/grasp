package service

import (
	"context"
	"crypto/rand"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"sandbox-gateway/internal/driver"
	"sandbox-gateway/internal/driver/fake"
	"sandbox-gateway/internal/models"

	"github.com/cocofhu/grasp/link"
)

// Keep the provider unresolved across the first reply. A peer must finish
// the persisted launch even when the replacement itself is not yet visible.
type replacingGuest struct {
	*fake.Driver
	unavailable, dispatched, visible bool
}

func (d *replacingGuest) SnapshotReplacement(context.Context, string) (bool, error) {
	if d.unavailable {
		return false, context.DeadlineExceeded
	}
	return true, nil
}

func (d *replacingGuest) Status(ctx context.Context, id string) (driver.Status, error) {
	if d.dispatched && !d.visible {
		return driver.StatusPending, nil
	}
	return d.Driver.Status(ctx, id)
}

func (d *replacingGuest) StartSnapshot(ctx context.Context, spec driver.Spec) error {
	if !d.dispatched {
		d.dispatched = true
		return context.DeadlineExceeded
	}
	if !d.visible {
		return nil
	}
	_, err := d.Create(ctx, spec)
	return err
}

func TestSnapshotProjectRequiresCurrentWriter(t *testing.T) {
	ctx := t.Context()
	s, base := sharedService(t)
	poolDelivery(t, s, "https://pool.invalid", "http://reader.invalid")
	row, err := s.Create(ctx, CreateRequest{Bootstrap: testBatch(), Env: map[string]string{"GRASP_PROJECT_RUNTIME": "1"}})
	if err != nil {
		t.Fatal(err)
	}
	id := row.ID
	waitSvcRunning(t, s, id)
	// Running is visible before the create worker releases the lifecycle
	// lock. The pause observation below only tries that lock once.
	s.workers.Wait()
	before := *base.LastCreate()
	old := runnerIdentity(before.Env)
	persistPause(t, s, id)
	d := &replacingGuest{Driver: base, unavailable: true}
	s.drv = d
	start := func(svc *SandboxService) error { return svc.StartPrepared(ctx, id, driver.StartOptions{}) }
	if !errors.Is(start(s), context.DeadlineExceeded) || d.dispatched {
		t.Fatal("unconfirmed source dispatched a replacement")
	}
	d.unavailable = false
	if !errors.Is(start(s), context.DeadlineExceeded) || !d.dispatched {
		t.Fatal("missing pending launch")
	}
	pending, err := s.Get(id)
	if err != nil || pending.Status != models.StatusCreating {
		t.Fatal("lost restore intent", err)
	}
	peer := New(d, replicaStore(t), s.cfg)
	if err := start(peer); !errors.Is(err, ErrRestorePending) {
		t.Fatal("unverified replacement acknowledged", err)
	}
	d.visible = true
	if err := start(peer); err != nil {
		t.Fatal(err)
	}
	next := *base.LastCreate()
	current := runnerIdentity(next.Env)
	grant, err := s.cfg.Pool.unsealBoot(next)
	if err != nil || grant.Generation != current.Generation || current.Generation == old.Generation || old.Key == current.Key ||
		next.Env["SANDBOX_INJECT_HEADERS"] != "" || next.Env["GRASP_RUNTIME_URL"] != "" || next.WorkspaceDir != before.WorkspaceDir {
		t.Fatal("replacement reused a boot credential or lost its workspace", err)
	}
	ready, err := s.Get(id)
	if err != nil || ready.EnvJSON != pending.EnvJSON || ready.Status != models.StatusRunning || s.currentRunner(ctx, id, old.Binding()) {
		t.Fatal("retry changed the launch or accepted the source", err)
	}
	checkSnapshotWriter(t, peer, current, next)
}

func checkSnapshotWriter(t *testing.T, s *SandboxService, a link.Agent, spec driver.Spec) {
	t.Helper()
	ctx := t.Context()
	id, launch, root := a.Instance, a.Binding(), spec.WorkspaceDir
	if spec.RestoreWriter == "" || s.RunnerOnline(ctx, id, launch) {
		t.Fatal("missing private restore")
	}
	revision := WorkspaceRevision(spec.RestoreWriter)
	if _, err := s.WorkspaceRestore(ctx, id, launch, root, revision, ""); err == nil {
		t.Fatal("claimed before registration")
	}
	connectRunner(t, s.RegisterRunner, a, 'B')
	for deadline := time.Now().Add(5 * time.Second); !s.RunnerOnline(ctx, id, spec.RestoreWriter); {
		if time.Now().After(deadline) {
			t.Fatal("missing private Runner")
		}
		time.Sleep(10 * time.Millisecond)
	}
	writer, err := s.WorkspaceRestore(ctx, id, launch, root, revision, "")
	if err != nil || writer == "" || writer == spec.RestoreWriter {
		t.Fatal("claim failed", err)
	}
	if _, err := s.WorkspaceRestore(ctx, id, launch, root, revision, ""); err == nil {
		t.Fatal("stale revision accepted")
	}
	route, ok := s.store.RunnerRoutes().Lookup(ctx, a.Pool, id, launch)
	if !ok {
		t.Fatal("missing route")
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { s.ServeForward(w, r, id) }))
	defer server.Close()
	probe := func(token, owner string) error {
		open := link.OpenRequest{Target: link.Target{Service: link.Activity}, Operation: rand.Text(), Connection: route.Connection}
		conn, err := link.DialForward(ctx, &http.Transport{DialContext: (&net.Dialer{}).DialContext}, server.URL, s.cfg.Pool.Secret, token, open, a.Pool, owner)
		if conn != nil {
			_ = conn.Close()
		}
		return err
	}
	if !errors.Is(probe(writer, route.Owner), link.ErrOffline) || !errors.Is(probe(launch, route.Owner), link.ErrRelocate) {
		t.Fatal("premature activity over a forwarded stream")
	}
	if _, err := s.WorkspaceRestore(ctx, id, launch, root, "", writer); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(probe(writer, route.Owner), link.ErrRelocate) || !errors.Is(probe(launch, rand.Text()), link.ErrRelocate) {
		t.Fatal("obsolete writer or owner accepted")
	}
	if err := probe(launch, route.Owner); err != nil {
		t.Fatal(err)
	}
}
