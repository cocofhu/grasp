package e2b

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"sandbox-gateway/internal/cluster"
	"sandbox-gateway/internal/driver"
	"sandbox-gateway/internal/service"
)

func TestSlowStatusAllowsRenewal(t *testing.T) {
	p := newLifecycleProvider(t)
	s, st, cfg, sb := liveService(t, p)
	// Use the temporary schema created by liveService, with independent
	// PostgreSQL connections, Redis client and maintenance slots.
	db, err := sql.Open("pgx", os.Getenv("SBGW_DB_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	opts := s.opts
	opts.Cluster, err = cluster.Open(db, opts.OwnerID, os.Getenv("TEST_REDIS_URL"), "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=")
	if err != nil {
		t.Fatal(err)
	}
	defer opts.Cluster.Close()
	peer, err := NewUnstarted(opts)
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	s.statuses.Delete(sb.ID)
	entered, release := make(chan struct{}), make(chan struct{})
	delayed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(entered)
		<-release
		p.serve(w, r)
	}))
	defer delayed.Close()
	s.client.apiOrigin, err = url.Parse(delayed.URL)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		status, err := service.New(s, st, cfg).Status(ctx, sb.ID)
		if err == nil && status != driver.StatusRunning {
			err = errors.New("lost live status")
		}
		done <- err
	}()
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		close(release)
		t.Fatal("missing provider lookup")
	}
	if _, err := peer.maintainGuest(ctx, sb.ID, time.Second); err != nil {
		t.Error(err)
	}
	p.mu.Lock()
	renewed := p.renewed
	p.mu.Unlock()
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if renewed != 1 {
		t.Error("foreground status blocked renewal on another replica")
	}
}

func TestPartialOrphanFailureDoesNotBlockCleanup(t *testing.T) {
	p := newLifecycleProvider(t)
	s, st, cfg, sb := liveService(t, p)
	ctx := t.Context()
	for _, id := range []string{"a-sick", "b-ready"} {
		if _, err := s.Create(ctx, lifecycleSpec(id)); err != nil {
			t.Fatal(err)
		}
	}
	p.mu.Lock()
	p.beforeRequest = func(r *http.Request) {
		p.getStatus = 0
		if r.URL.Path == "/sandboxes/guest-2" && r.Method == http.MethodGet {
			p.getStatus = 503
		}
	}
	p.mu.Unlock()
	svc := service.New(s, st, cfg)
	n, err := svc.SweepOrphans(ctx)
	if err == nil || n != 1 {
		t.Fatalf("expected one confirmed cleanup and a partial error, got %d %v", n, err)
	}
	if _, err := s.Get(ctx, "b-ready"); !errors.Is(err, ErrNotFound) {
		t.Fatal("healthy orphan retained", err)
	}
	p.mu.Lock()
	p.beforeRequest = nil
	p.getStatus = 0
	p.mu.Unlock()
	if n, err := svc.SweepOrphans(ctx); err != nil || n != 1 {
		t.Fatal("could not retry remaining guest", n, err)
	}
	if _, err := s.Get(ctx, sb.ID); err != nil {
		t.Fatal("lost managed guest", err)
	}
}

func TestDelayedStatusCannotPauseReplacement(t *testing.T) {
	p := newLifecycleProvider(t)
	s := newManualMaintenanceGateway(t, p)
	peer, err := NewUnstarted(s.opts)
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	spec := lifecycleSpec("old")
	if _, err := s.Create(ctx, spec); err != nil {
		t.Fatal(err)
	}
	p.mu.Lock()
	p.sandboxes["guest-1"].State = "paused"
	p.mu.Unlock()
	entered, release := make(chan struct{}), make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		old := httptest.NewRecorder()
		p.serve(old, r)
		close(entered)
		<-release
		w.WriteHeader(old.Code)
		_, _ = w.Write(old.Body.Bytes())
	}))
	defer server.Close()
	s.client.apiOrigin, err = url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { _, err := s.Status(ctx, spec.ID); done <- err }()
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		close(release)
		t.Fatal("missing observation")
	}
	bounded, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	err = peer.Reinstall(bounded, spec, false)
	close(release)
	if observed := <-done; err != nil || observed == nil {
		t.Fatal("stale response accepted or replacement blocked", err, observed)
	}
	if err := peer.with(ctx, spec.ID, func(_ context.Context, d *Driver) error {
		r := d.entries[spec.ID].record
		if r.Phase != "running" || r.Provider.ID != "guest-2" {
			return errors.New("overwrote replacement")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestProbeMissAndFailure(t *testing.T) {
	p := newLifecycleProvider(t)
	s := newManualMaintenanceGateway(t, p)
	ctx := t.Context()
	spec := lifecycleSpec("check")
	if st, err := s.Status(ctx, spec.ID); err != nil || st != driver.StatusNotFound {
		t.Fatal(st, err)
	}
	if _, err := s.Create(ctx, spec); err != nil {
		t.Fatal(err)
	}
	p.mu.Lock()
	p.getStatus = 503
	p.mu.Unlock()
	if st, err := s.Status(ctx, spec.ID); err == nil || st != driver.StatusError {
		t.Fatal(st, err)
	}
	p.mu.Lock()
	p.getStatus = 0
	p.mu.Unlock()
	if h, err := s.Get(ctx, spec.ID); err != nil || h.Status != driver.StatusRunning {
		t.Fatal(err)
	}
}

func TestOverlappingStatusUsesOneLookup(t *testing.T) {
	p := newLifecycleProvider(t)
	s := newManualMaintenanceGateway(t, p)
	ctx := t.Context()
	const id = "overlap"
	if _, err := s.Create(ctx, lifecycleSpec(id)); err != nil {
		t.Fatal(err)
	}
	entered, release := make(chan struct{}, 3), make(chan struct{})
	delayed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		entered <- struct{}{}
		select {
		case <-release:
			p.serve(w, r)
		case <-r.Context().Done():
		}
	}))
	defer delayed.Close()
	var err error
	s.client.apiOrigin, err = url.Parse(delayed.URL)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 2)
	request := func() {
		_, err := s.Status(ctx, id)
		done <- err
	}
	go request()
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		close(release)
		t.Fatal("no probe")
	}
	if _, checked, err := s.TryStatus(ctx, id); err != nil || checked {
		t.Error("duplicated background probe", err)
	}
	bounded, cancel := context.WithTimeout(ctx, 80*time.Millisecond)
	defer cancel()
	if _, err := s.Status(bounded, id); !errors.Is(err, context.DeadlineExceeded) {
		t.Error("waiter ignored cancellation", err)
	}
	go request()
	close(release)
	for range 2 {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
	if len(entered) != 0 {
		t.Fatal("duplicate provider lookup")
	}
}

func TestOrphanSweepProgressPastSlowQueries(t *testing.T) {
	p := newLifecycleProvider(t)
	s, st, cfg, _ := liveService(t, p)
	ctx := t.Context()
	for _, id := range []string{"a", "b", "c", "d", "e"} {
		if _, err := s.Create(ctx, lifecycleSpec(id)); err != nil {
			t.Fatal(err)
		}
	}
	delayed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			switch r.URL.Path {
			case "/sandboxes/guest-3", "/sandboxes/guest-4", "/sandboxes/guest-5":
				<-r.Context().Done()
				return
			}
		}
		p.serve(w, r)
	}))
	defer delayed.Close()
	original := s.client.apiOrigin
	var err error
	s.client.apiOrigin, err = url.Parse(delayed.URL)
	if err != nil {
		t.Fatal(err)
	}
	svc := service.New(s, st, cfg)
	removed := 0
	for range 3 {
		sweep, cancel := context.WithTimeout(ctx, 600*time.Millisecond)
		n, err := svc.SweepOrphans(sweep)
		cancel()
		if err == nil {
			t.Error("slow orphan query was not reported")
		}
		removed += n
		if removed == 2 {
			break
		}
	}
	if removed != 2 {
		t.Error("missed healthy orphans", removed)
	}
	s.client.apiOrigin = original
	if n, err := svc.SweepOrphans(ctx); err != nil || n != 3 {
		t.Error("unconfirmed guests lost", n, err)
	}
}

func TestOrphanCursorSurvivesInterruptedSweep(t *testing.T) {
	p := newLifecycleProvider(t)
	s := newManualMaintenanceGateway(t, p)
	ctx := t.Context()
	for _, id := range []string{"a", "b", "c"} {
		if _, err := s.Create(ctx, lifecycleSpec(id)); err != nil {
			t.Fatal(err)
		}
	}
	peer, err := NewUnstarted(s.opts)
	if err != nil {
		t.Fatal(err)
	}
	var visits []string
	for _, gw := range []*Shared{s, peer, s, peer} {
		scan, cancel := context.WithCancel(ctx)
		err := gw.WalkOrphans(scan, nil, func(h *driver.Handle) error {
			visits = append(visits, h.ID)
			cancel()
			return nil
		})
		cancel()
		if !errors.Is(err, context.Canceled) {
			t.Fatal("cancellation lost", err)
		}
	}
	if strings.Join(visits, "") != "cbac" {
		t.Fatal("lost scan progress", visits)
	}
}

func TestOrphanSweepRetiresMissingRestoredGuest(t *testing.T) {
	p := newLifecycleProvider(t)
	s, st, cfg, sb := liveService(t, p)
	svc := service.New(s, st, cfg)
	ctx := t.Context()
	if err := svc.Stop(ctx, sb.ID, 2); err != nil {
		t.Fatal(err)
	}
	if err := svc.StartPrepared(ctx, sb.ID, driver.StartOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := svc.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	svc = service.New(s, st, cfg)
	h, err := s.Get(ctx, sb.ID)
	if err != nil || h.Status != driver.StatusRunning {
		t.Fatal("missing restored guest", err)
	}
	p.mu.Lock()
	guest := p.sandboxes[h.Name]
	delete(p.sandboxes, h.Name)
	p.mu.Unlock()
	checkRetained := func(failure bool) {
		t.Helper()
		if n, err := svc.SweepOrphans(ctx); n != 0 || (err != nil) != failure {
			t.Fatal("unexpected orphan cleanup", n, err)
		}
		p.mu.Lock()
		defer p.mu.Unlock()
		if len(p.snapshots) != 1 {
			t.Fatal("lost checkpoint before confirmation")
		}
	}
	checkRetained(false)
	if err := st.Delete(ctx, sb.ID); err != nil {
		t.Fatal(err)
	}
	p.mu.Lock()
	p.getStatus = http.StatusServiceUnavailable
	p.mu.Unlock()
	checkRetained(true)
	p.mu.Lock()
	p.getStatus = 0
	guest.Metadata[ownerLabel] = "another"
	p.sandboxes[h.Name] = guest
	p.mu.Unlock()
	checkRetained(true)
	p.mu.Lock()
	delete(p.sandboxes, h.Name)
	p.mu.Unlock()
	if n, err := svc.SweepOrphans(ctx); n != 1 || err != nil {
		t.Fatal("missing guest left an orphan journal", n, err)
	}
	if n, err := svc.SweepOrphans(ctx); n != 0 || err != nil {
		t.Fatal("cleanup not idempotent", n, err)
	}
	if _, err := s.Get(ctx, sb.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal("journal retained", err)
	}
	if running, cleanup, err := s.maintenancePlan(ctx); err != nil || len(running)+len(cleanup) != 0 {
		t.Fatal("orphan scheduled for maintenance", running, cleanup, err)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.snapshots) != 0 || p.snapshotDeleted != 1 {
		t.Fatal("snapshot retained", len(p.snapshots))
	}
}
