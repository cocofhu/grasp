package e2b

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"sandbox-gateway/internal/api"
	"sandbox-gateway/internal/cluster"
	"sandbox-gateway/internal/config"
	"sandbox-gateway/internal/driver"
	"sandbox-gateway/internal/models"
	"sandbox-gateway/internal/service"
	"sandbox-gateway/internal/store"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestTwoReplicasShareProviderJournal(t *testing.T) {
	url := os.Getenv("TEST_REDIS_URL")
	if url == "" {
		t.Skip("set TEST_REDIS_URL for multi-replica lifecycle tests")
	}
	provider := newLifecycleProvider(t)
	opts := lifecycleOptions(t, provider)
	ctx := t.Context()
	open := func() *Shared {
		coord, err := cluster.Open(opts.Cluster.DB, t.Name(), url, "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(coord.Close)
		o := opts
		o.Cluster = coord
		o.RenewInterval = time.Second
		s, err := NewUnstarted(o)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = s.Close() })
		return s
	}
	a, b := open(), open()
	spec := lifecycleSpec("two-replicas")
	id := spec.ID
	if a.Name() != "e2b" {
		t.Fatal(a.Name())
	}
	if _, err := a.Create(ctx, spec); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Create(ctx, spec); err == nil {
		t.Fatal("duplicate create")
	}
	if h, err := b.Get(ctx, id); err != nil || h.Status != driver.StatusRunning {
		t.Fatal("read from peer", err)
	}
	// List intentionally skips guests locked by a renewal. Check the idle
	// inventory before starting either replica's maintenance loop.
	if rows, err := b.List(ctx); err != nil || len(rows) != 1 || rows[0].ID != id {
		t.Fatalf("shared inventory: %v, %v", rows, err)
	}
	a.StartMaintenance()
	b.StartMaintenance()
	if _, err := b.Logs(ctx, id, 10); err != nil {
		t.Fatal("logs", err)
	}
	if err := b.Stop(ctx, id); err != nil {
		t.Fatal("stop", err)
	}
	if err := a.Start(ctx, id); err != nil {
		t.Fatal("resume", err)
	}
	if err := b.Reinstall(ctx, spec, true); err == nil {
		t.Fatal("invalid retained reinstall accepted")
	}
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		provider.mu.Lock()
		n := provider.renewed
		provider.mu.Unlock()
		if n > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("remaining gateway did not renew lease")
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err := b.Destroy(ctx, id); err != nil {
		t.Fatal(err)
	}
	if st, err := b.Status(ctx, id); err != nil || st != driver.StatusNotFound {
		t.Fatal("destroy", err)
	}
	if _, err := b.Get(ctx, id); !errors.Is(err, ErrNotFound) {
		t.Fatal("missing record", err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := b.List(cancelled); err == nil {
		t.Fatal("cancelled list succeeded")
	}
	if _, err := b.Get(cancelled, id); err == nil {
		t.Fatal("cancelled lease acquired")
	}
	if _, err := b.opts.Cluster.Write(ctx, "e2b/"+id, "", "invalid journal"); err != nil {
		t.Fatal(err)
	}
	if _, err := b.List(ctx); err == nil {
		t.Fatal("malformed journal accepted")
	}
}

func newManualMaintenanceGateway(t *testing.T, provider *lifecycleProvider) *Shared {
	t.Helper()
	url := os.Getenv("TEST_REDIS_URL")
	if url == "" {
		t.Skip("dedicated Redis required")
	}
	o := lifecycleOptions(t, provider)
	o.OwnerID = rand.Text()
	coord, err := cluster.Open(o.Cluster.DB, o.OwnerID, url, "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(coord.Close)
	o.Cluster = coord
	o.Lease = 30 * time.Second
	o.RenewInterval = time.Second
	s, err := NewUnstarted(o)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestInterruptedBootstrapBeforeCleanup(t *testing.T) {
	p := newLifecycleProvider(t)
	s := newManualMaintenanceGateway(t, p)
	ctx := t.Context()
	id := "interrupted"
	if _, err := s.Create(ctx, lifecycleSpec(id)); err != nil {
		t.Fatal(err)
	}
	// Model a crash after the provider ID is durable but before bootstrap commits.
	err := s.with(ctx, id, func(ctx context.Context, d *Driver) error {
		r := &d.entries[id].record
		r.Phase = "creating"
		return d.save(r)
	})
	if err != nil {
		t.Fatal(err)
	}
	if status, err := s.Status(ctx, id); err != nil || status != driver.StatusError {
		t.Fatalf("interrupted guest advertised as %s: %v", status, err)
	}
	if h, err := s.Get(ctx, id); err != nil || h.Status != driver.StatusError {
		t.Fatalf("incomplete bootstrap returned as ready: %v", err)
	}
	if err = s.with(ctx, id, func(ctx context.Context, d *Driver) error { d.sweepEntry(ctx, d.entries[id]); return nil }); err != nil {
		t.Fatal(err)
	}
	if st, err := s.Status(ctx, id); err != nil || st != driver.StatusNotFound {
		t.Fatalf("cleanup: %s %v", st, err)
	}
}

func TestMaintenanceSkipsBusyGuest(t *testing.T) {
	p := newLifecycleProvider(t)
	s := newManualMaintenanceGateway(t, p)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	for _, id := range []string{"a-busy", "b-running"} {
		if _, err := s.Create(ctx, lifecycleSpec(id)); err != nil {
			t.Fatal(err)
		}
	}
	unlock, err := s.opts.Cluster.Lock(ctx, "provider/a-busy")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { defer close(done); s.maintain(ctx) }()
	defer func() {
		cancel()
		<-done
		if unlock != nil {
			unlock.Release()
		}
	}()
	deadline := time.Now().Add(2500 * time.Millisecond)
	for {
		p.mu.Lock()
		n := p.renewed
		p.mu.Unlock()
		if n > 0 {
			cancel()
			<-done
			unlock.Release()
			unlock = nil
			// A busy guest must not have consumed its renewal interval.
			if _, err := s.maintainGuest(t.Context(), "a-busy", s.renewalBudget(2)); err != nil {
				t.Fatal(err)
			}
			p.mu.Lock()
			defer p.mu.Unlock()
			if p.renewed != n+1 {
				t.Fatal("retry after lock release skipped renewal")
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("busy guest blocked renewal of an independent guest")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestListSkipsBusyGuest(t *testing.T) {
	s := newManualMaintenanceGateway(t, newLifecycleProvider(t))
	for _, id := range []string{"a-busy", "b-running"} {
		if _, err := s.Create(t.Context(), lifecycleSpec(id)); err != nil {
			t.Fatal(err)
		}
	}
	unlock, err := s.opts.Cluster.Lock(t.Context(), "provider/a-busy")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	if _, checked, err := s.TryStatus(ctx, "a-busy"); err != nil || checked {
		t.Fatal("busy probe", checked, err)
	}
	if st, checked, err := s.TryStatus(ctx, "b-running"); err != nil || !checked || st != driver.StatusRunning {
		t.Fatal("ready probe", st, checked, err)
	}
	if attempted, err := s.TryDestroy(ctx, "a-busy"); err != nil || attempted {
		t.Fatal("busy cleanup", attempted, err)
	}
	live, err := s.List(ctx)
	unlock.Release()
	if err != nil || len(live) != 1 || live[0].ID != "b-running" {
		t.Fatalf("busy guest blocked inventory: %v %v", live, err)
	}
	if live, err = s.List(ctx); err != nil || len(live) != 2 {
		t.Fatalf("incomplete inventory: %v %v", live, err)
	}
	if attempted, err := s.TryDestroy(ctx, "a-busy"); err != nil || !attempted {
		t.Fatal("retry cleanup", attempted, err)
	}
}

func TestSlowProviderQueueCannotStarveRenewals(t *testing.T) {
	t.Run("slow probes", func(t *testing.T) { checkBusyProvider(t, false) })
	t.Run("slow deletes", func(t *testing.T) { checkBusyProvider(t, true) })
}

func checkBusyProvider(t *testing.T, deleting bool) {
	t.Helper()
	p := newLifecycleProvider(t)
	s := newManualMaintenanceGateway(t, p)
	for i := 1; i <= 9; i++ {
		id := fmt.Sprintf("guest-%d", i)
		if _, err := s.Create(t.Context(), lifecycleSpec(id)); err != nil {
			t.Fatal(err)
		}
		if deleting && i <= 8 {
			if err := s.with(t.Context(), id, func(_ context.Context, d *Driver) error {
				r := &d.entries[id].record
				r.Phase = "deleting"
				return d.save(r)
			}); err != nil {
				t.Fatal(err)
			}
		}
	}
	renewed := make(chan struct{}, 1)
	blocked := make(chan struct{}, 16)
	want := 8
	if deleting {
		want = 2
	}
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path != "/sandboxes/guest-9" {
			select {
			case blocked <- struct{}{}:
			default:
			}
			<-r.Context().Done()
			return
		}
		p.serve(w, r)
		if r.URL.Path == "/sandboxes/guest-9/timeout" {
			select {
			case renewed <- struct{}{}:
			default:
			}
		}
	}))
	defer slow.Close()
	var err error
	s.client.apiOrigin, err = url.Parse(slow.URL)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); s.maintain(ctx) }()
	defer func() { cancel(); <-done }()
	deadline := time.After(4 * time.Second)
	for range want {
		select {
		case <-blocked:
		case <-deadline:
			t.Fatal("provider requests did not saturate workers")
		}
	}
	select {
	case <-renewed:
	case <-deadline:
		t.Fatal("slow guests blocked independent renewal")
	}
}

func TestRenewalBudgetLeavesTimeForAnotherPass(t *testing.T) {
	s := &Shared{opts: Options{Lease: 30 * time.Second, RenewInterval: 10 * time.Second}}
	if got := s.renewalBudget(80); got != time.Second {
		t.Fatalf("budget for ten batches: %s", got)
	}
}

func TestReinstallGenerationChecksLiveGuest(t *testing.T) {
	p := newLifecycleProvider(t)
	s := newManualMaintenanceGateway(t, p)
	ctx := t.Context()
	spec := lifecycleSpec("replace")
	spec.Labels[reinstallLabel] = "caller-supplied"
	if _, err := s.Create(ctx, spec); err != nil {
		t.Fatal(err)
	}
	if got, err := s.ReinstallID(ctx, spec.ID); err != nil || got != "" {
		t.Fatal(got, err)
	}
	spec.ReinstallID = "replacement"
	if err := s.Reinstall(ctx, spec, false); err != nil {
		t.Fatal(err)
	}
	if got, err := s.ReinstallID(ctx, spec.ID); err != nil || got != spec.ReinstallID {
		t.Fatal(got, err)
	}
	p.mu.Lock()
	for _, guest := range p.sandboxes {
		guest.Metadata[reinstallLabel] = "previous"
	}
	p.mu.Unlock()
	if got, err := s.ReinstallID(ctx, spec.ID); err != nil || got != "" {
		t.Fatal("accepted wrong generation", got, err)
	}
}

func liveService(t *testing.T, p *lifecycleProvider) (*Shared, *store.Store, service.Config, *models.Sandbox) {
	t.Helper()
	s := newManualMaintenanceGateway(t, p)
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: s.opts.Cluster.DB}))
	if err != nil {
		t.Fatal(err)
	}
	st := store.New(db)
	st.C = s.opts.Cluster
	cfg := service.Config{
		Pool:  service.Pool{ID: "local", RunnerURL: "wss://pool.example/runner", Secret: strings.Repeat("a", 40)},
		Image: "prepared-image", Resources: config.ResourcePolicy{Defaults: config.ResourceDefaults{
			DefaultCPUCores: 2, DefaultMemoryMB: 3072, DefaultDiskGi: 20,
		}},
	}
	ctx := t.Context()
	creator := service.New(s, st, cfg)
	sb, err := creator.Create(ctx, service.CreateRequest{Env: lifecycleSpec("test").Env})
	if err != nil {
		t.Fatal(err)
	}
	if err := creator.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	before, err := st.Get(ctx, sb.ID)
	if err != nil || before.Status != models.StatusRunning {
		t.Fatal("missing running sandbox", err)
	}
	return s, st, cfg, before
}

func TestQueuedReinstallRetainsBinding(t *testing.T) {
	p := newLifecycleProvider(t)
	s, st, cfg, before := liveService(t, p)
	ctx := t.Context()
	cfg.FinalizeTimeout = 300 * time.Millisecond
	svc := service.New(s, st, cfg)
	var guards []*cluster.Guard
	for i := range 4 {
		g, err := s.opts.Cluster.Lock(ctx, fmt.Sprintf("provider/busy-%d", i))
		if err != nil {
			t.Fatal(err)
		}
		guards = append(guards, g)
	}
	if err := svc.Reinstall(ctx, before.ID, false); err != nil {
		t.Fatal(err)
	}
	if err := svc.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	for _, g := range guards {
		g.Release()
	}
	peer := service.New(s, st, cfg)
	for range 3 {
		peer.ReconcileOnStartup(ctx)
	}
	after, err := st.Get(ctx, before.ID)
	if err != nil {
		t.Fatal(err)
	}
	if after.Status != models.StatusRunning || after.Error == "" || after.EnvJSON != before.EnvJSON || after.SpecJSON != before.SpecJSON {
		t.Errorf("admission timeout changed the original workload: %s %s", after.Status, after.Error)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.created != 1 || p.deleted != 0 {
		t.Fatal("queued operation reached provider")
	}
}

func TestReinstallRefusalKeepsLiveRuntimeBinding(t *testing.T) {
	s, st, cfg, before := liveService(t, newLifecycleProvider(t))
	ctx := t.Context()
	sb := before
	svc := service.New(s, st, cfg)
	router := api.NewControlRouter(api.NewHandler(svc), &config.Config{Driver: "e2b", E2B: &config.E2BConfig{}})
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/sandboxes/"+sb.ID+"/reinstall", strings.NewReader("{\"preserveData\":true}")))
	if err := svc.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	if w.Code != http.StatusBadRequest {
		t.Errorf("preserving reinstall returned %d", w.Code)
	}
	after, err := st.Get(ctx, sb.ID)
	if err != nil || *before != *after {
		t.Fatal("rejected reinstall changed the saved workload or Runtime credentials", err)
	}
	if status, err := svc.Status(ctx, sb.ID); err != nil || status != driver.StatusRunning {
		t.Fatal("original workload unavailable", status, err)
	}
}

func TestRenewalAllowsTwoCallsLongerThanSchedulingInterval(t *testing.T) {
	p := newLifecycleProvider(t)
	s := newManualMaintenanceGateway(t, p)
	ctx := t.Context()
	const id = "slow-healthy"
	if _, err := s.Create(ctx, lifecycleSpec(id)); err != nil {
		t.Fatal(err)
	}
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
			return
		case <-time.After(600 * time.Millisecond):
			p.serve(w, r)
		}
	}))
	defer slow.Close()
	var err error
	s.client.apiOrigin, err = url.Parse(slow.URL)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.maintainGuest(ctx, id, s.renewalBudget(1)); err != nil {
		t.Fatal(err)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.renewed != 1 {
		t.Fatal("serial lookup and renewal exhausted the scheduling interval")
	}
}

func TestSharedStatusCacheFollowsJournalRevision(t *testing.T) {
	p := newLifecycleProvider(t)
	s := newManualMaintenanceGateway(t, p)
	peer, err := NewUnstarted(s.opts)
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	spec := lifecycleSpec("cached")
	if _, err := s.Create(ctx, spec); err != nil {
		t.Fatal(err)
	}
	requests := func() int { p.mu.Lock(); defer p.mu.Unlock(); return p.getRequests }
	before := requests()
	for range 10 {
		if st, err := s.Status(ctx, spec.ID); err != nil || st != driver.StatusRunning {
			t.Fatal(st, err)
		}
	}
	if got := requests() - before; got != 1 {
		t.Errorf("status issued %d provider requests", got)
	}
	if err := peer.Reinstall(ctx, spec, false); err != nil {
		t.Fatal(err)
	}
	p.mu.Lock()
	p.sandboxes["guest-2"].State = "paused"
	p.mu.Unlock()
	if st, err := s.Status(ctx, spec.ID); err != nil || st != driver.StatusStopped {
		t.Fatal("stale status after peer replacement", st, err)
	}
}

func TestRenewalWithBusyForeground(t *testing.T) {
	p := newLifecycleProvider(t)
	s := newManualMaintenanceGateway(t, p)
	ctx := t.Context()
	if _, err := s.Create(ctx, lifecycleSpec("live")); err != nil {
		t.Fatal(err)
	}
	// Hold every slot used by foreground requests on unrelated guests.
	for i := range 32 {
		g, err := s.opts.Cluster.TryLock(ctx, fmt.Sprintf("provider/busy-%d", i))
		if err != nil {
			t.Fatal(err)
		}
		if g == nil {
			break
		}
		defer g.Release()
	}
	g, err := s.opts.Cluster.Lock(ctx, "lifecycle/live")
	if err != nil {
		t.Fatal(err)
	}
	defer g.Release()
	if _, err := s.maintainGuest(ctx, "live", s.renewalBudget(1)); err != nil {
		t.Fatal(err)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.renewed != 1 {
		t.Fatal("foreground calls exhausted renewal capacity")
	}
}

func TestRenewalIgnoresPausedBacklog(t *testing.T) {
	p := newLifecycleProvider(t)
	s := newManualMaintenanceGateway(t, p)
	ctx := t.Context()
	s.opts.RenewInterval = 10 * time.Second
	if _, err := s.Create(ctx, lifecycleSpec("running")); err != nil {
		t.Fatal(err)
	}
	if err := s.with(ctx, "running", func(_ context.Context, d *Driver) error {
		for i := range 79 {
			r := d.entries["running"].record
			r.revision, r.ID, r.Phase = "", fmt.Sprintf("paused-%02d", i), "paused"
			r.Provider.Metadata = maps.Clone(r.Provider.Metadata)
			r.Provider.Metadata[idLabel] = r.ID
			if err := d.save(&r); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	renewed := delayRenewal(t, p, s, 600*time.Millisecond)
	run, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { defer close(done); s.maintain(run) }()
	defer func() { cancel(); <-done }()
	select {
	case <-renewed:
	case <-time.After(2300 * time.Millisecond):
		t.Fatal("paused journals consumed the running guest's budget")
	}
}

func TestRenewalIgnoresInitialExpiry(t *testing.T) {
	p := newLifecycleProvider(t)
	s := newManualMaintenanceGateway(t, p)
	ctx := t.Context()
	if _, err := s.Create(ctx, lifecycleSpec("renewed")); err != nil {
		t.Fatal(err)
	}
	delayRenewal(t, p, s, 180*time.Millisecond)
	err := s.with(ctx, "renewed", func(ctx context.Context, d *Driver) error {
		e := d.entries["renewed"]
		e.record.Provider.EndAt = time.Now().Add(900 * time.Millisecond)
		d.renewEntry(ctx, e, 3*time.Second)
		d.renewEntry(ctx, e, 3*time.Second)
		return nil
	})
	p.mu.Lock()
	defer p.mu.Unlock()
	if err != nil || p.renewed != 2 {
		t.Fatal("old expiry truncated the second renewal", p.renewed, err)
	}
}

func delayRenewal(t *testing.T, p *lifecycleProvider, s *Shared, delay time.Duration) <-chan struct{} {
	t.Helper()
	renewed := make(chan struct{}, 4)
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Let net/http observe a cancelled POST while the provider is busy.
		body, err := io.ReadAll(r.Body)
		if err != nil {
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		select {
		case <-r.Context().Done():
			return
		case <-time.After(delay):
			p.serve(w, r)
			if strings.HasSuffix(r.URL.Path, "/timeout") {
				select {
				case renewed <- struct{}{}:
				default:
				}
			}
		}
	}))
	t.Cleanup(slow.Close)
	var err error
	s.client.apiOrigin, err = url.Parse(slow.URL)
	if err != nil {
		t.Fatal(err)
	}
	return renewed
}

func TestLogDownloadDoesNotBlockRenewal(t *testing.T) {
	p := newLifecycleProvider(t)
	p.logs = "original guest"
	s, _, _, sb := liveService(t, p)
	ctx := t.Context()
	peer, err := NewUnstarted(s.opts)
	if err != nil {
		t.Fatal(err)
	}
	entered, release := make(chan struct{}), make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(entered)
		<-release
		p.serve(w, r)
	}))
	defer server.Close()
	s.client.sandboxOrigin, err = url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan bool, 1)
	go func() {
		logs, err := s.Logs(ctx, sb.ID, 1)
		done <- logs == "" && err != nil && strings.Contains(err.Error(), "guest changed")
	}()
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		close(release)
		t.Fatal("log download not started")
	}
	if _, err := peer.maintainGuest(ctx, sb.ID, time.Second); err != nil {
		t.Error(err)
	}
	p.mu.Lock()
	if p.renewed != 1 {
		t.Error("download prevented lease renewal")
	}
	p.mu.Unlock()
	err = peer.tryWith(ctx, sb.ID, func(_ context.Context, d *Driver) error { return d.save(&d.entries[sb.ID].record) })
	if err != nil {
		t.Error(err)
	}
	close(release)
	if !<-done {
		t.Fatal("expected stale log download to be discarded")
	}
	if logs, err := peer.Logs(ctx, sb.ID, 1); err != nil || !strings.Contains(logs, "original guest") {
		t.Fatal("could not fetch current logs", err)
	}
}

func TestRenewalRetryAndPeerSuppression(t *testing.T) {
	p := newLifecycleProvider(t)
	s := newManualMaintenanceGateway(t, p)
	s.opts.RenewInterval = 10 * time.Second
	ctx := t.Context()
	const id = "retry"
	if _, err := s.Create(ctx, lifecycleSpec(id)); err != nil {
		t.Fatal(err)
	}
	peer, err := NewUnstarted(s.opts)
	if err != nil {
		t.Fatal(err)
	}
	p.mu.Lock()
	p.getStatus = 503
	p.mu.Unlock()
	_, _ = s.maintainGuest(ctx, id, time.Second)
	p.mu.Lock()
	p.getStatus = 0
	p.mu.Unlock()
	for _, g := range []*Shared{peer, s} {
		if _, err := g.maintainGuest(ctx, id, time.Second); err != nil {
			t.Fatal(err)
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.renewed != 1 {
		t.Fatalf("expected one accepted renewal after retry, got %d", p.renewed)
	}
}

func TestPoolBindsSandboxOrigin(t *testing.T) {
	for _, tc := range []struct{ name, initial, dialect string }{
		{"provider-domain", "", ""},
		{"proxy", "https://Proxy.example:443/", ""},
		{"ags", "https://Proxy.example:443/", DialectTencentAGS},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			s := newManualMaintenanceGateway(t, newLifecycleProvider(t))
			db, err := gorm.Open(postgres.New(postgres.Config{Conn: s.opts.Cluster.DB}))
			if err != nil {
				t.Fatal(err)
			}
			st := store.New(db)
			st.C = s.opts.Cluster
			start := func(origin string) error {
				opts := s.opts
				opts.SandboxURL, opts.Dialect = origin, tc.dialect
				peer, err := NewUnstarted(opts)
				if err != nil {
					t.Fatal(err)
				}
				pool := service.Pool{ID: "local", RunnerURL: "wss://pool.example/runner", Secret: strings.Repeat("a", 40), Target: peer.Target()}
				return pool.ValidateStore(ctx, st)
			}
			if err := start(tc.initial); err != nil {
				t.Fatal(err)
			}
			matching, different := "https://proxy.example", ""
			if tc.initial == "" {
				matching, different = different, matching
			}
			if err := start(matching); err != nil {
				t.Fatal("same routing mode and origin rejected", err)
			}
			for _, origin := range []string{different, "https://other.example", "http://proxy.example", "https://proxy.example:8443"} {
				if err := start(origin); err == nil {
					t.Errorf("admitted replica using a different sandbox endpoint %q", origin)
				}
			}
		})
	}
}

func TestRejectMismatchedProviderAccount(t *testing.T) {
	p := newLifecycleProvider(t)
	s, st, cfg, sb := liveService(t, p)
	ctx := t.Context()
	cfg.Pool.Target = s.Target()
	if err := cfg.Pool.ValidateStore(ctx, st); err != nil {
		t.Fatal(err)
	}
	other := s.opts
	other.APIKey = "other-account"
	peer, err := NewUnstarted(other)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Pool.Target = peer.Target()
	if err = cfg.Pool.ValidateStore(ctx, st); err == nil {
		t.Error("accepted a different account on the same endpoint")
	}
	p.mu.Lock()
	p.getStatus = 404
	p.mu.Unlock()
	if err = peer.Destroy(ctx, sb.ID); err == nil {
		t.Error("discarded the original account's private state")
	}
	p.mu.Lock()
	p.getStatus = 0
	p.mu.Unlock()
	if _, err = s.Get(ctx, sb.ID); err != nil {
		t.Fatal("lost journal", err)
	}
}

func TestReplacementSurvivesReadiness503(t *testing.T) {
	p := newLifecycleProvider(t)
	s, st, cfg, before := liveService(t, p)
	cfg.FinalizeTimeout = 4 * time.Second
	ctx := t.Context()
	reads := 0
	p.mu.Lock()
	p.beforeRequest = func(r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/sandboxes/guest-2" {
			reads++
			p.getStatus = 0
			// The first read validates the template before bootstrap.
			if reads == 2 {
				p.getStatus = http.StatusServiceUnavailable
			}
		}
	}
	p.mu.Unlock()
	svc := service.New(s, st, cfg)
	if err := svc.Reinstall(ctx, before.ID, false); err != nil {
		t.Fatal(err)
	}
	if err := svc.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	after, err := st.Get(ctx, before.ID)
	if err != nil {
		t.Fatal(err)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if reads < 3 || p.created != 2 || p.deleted != 1 || after.Status != models.StatusRunning || after.EnvJSON == before.EnvJSON {
		t.Fatalf("temporary failure after bootstrap: reads=%d status=%s", reads, after.Status)
	}
}

func TestSweepSkipsManagedGuestsBeforeProviderLookup(t *testing.T) {
	p := newLifecycleProvider(t)
	s, st, cfg, sb := liveService(t, p)
	ctx := t.Context()
	peer, err := NewUnstarted(s.opts)
	if err != nil {
		t.Fatal(err)
	}
	blocked, release := make(chan struct{}), make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/sandboxes/guest-1" {
			close(blocked)
			<-release
		}
		p.serve(w, r)
	}))
	defer server.Close()
	defer close(release)
	s.client.apiOrigin, err = url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { _, err := service.New(s, st, cfg).SweepOrphans(ctx); done <- err }()
	select {
	case <-blocked:
		t.Error("requested a managed guest during orphan collection")
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("orphan sweep stalled")
	}
	if _, err := peer.maintainGuest(ctx, sb.ID, time.Second); err != nil {
		t.Fatal(err)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.renewed != 1 || p.deleted != 0 {
		t.Fatal("orphan scan blocked a renewal or deleted the managed guest")
	}
}

func TestOrphanSnapshotRechecksGeneration(t *testing.T) {
	p := newLifecycleProvider(t)
	s := newManualMaintenanceGateway(t, p)
	peer, err := NewUnstarted(s.opts)
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	const id = "untracked"
	if _, err := s.Create(ctx, lifecycleSpec(id)); err != nil {
		t.Fatal(err)
	}
	entered, release := make(chan struct{}), make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/sandboxes/guest-1" {
			close(entered)
			<-release
		}
		p.serve(w, r)
	}))
	defer server.Close()
	s.client.apiOrigin, err = url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	result := make(chan []*driver.Handle, 1)
	go func() {
		rows, err := s.ListOrphans(ctx, nil)
		if err != nil {
			t.Error(err)
		}
		result <- rows
	}()
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		close(release)
		t.Fatal("scan did not reach provider")
	}
	if _, err := peer.maintainGuest(ctx, id, time.Second); err != nil {
		t.Error(err)
	}
	if err := peer.tryWith(ctx, id, func(_ context.Context, d *Driver) error { return d.save(&d.entries[id].record) }); err != nil {
		t.Error(err)
	}
	close(release)
	candidates := <-result
	if len(candidates) != 1 {
		t.Fatal("expected the prior inventory snapshot")
	}
	if attempted, err := peer.TryDestroyOrphan(ctx, candidates[0]); err != nil || attempted {
		t.Fatal("outdated orphan snapshot triggered deletion", err)
	}
	p.mu.Lock()
	updates, deletes := p.renewed, p.deleted
	p.mu.Unlock()
	if updates != 1 || deletes != 0 {
		t.Fatal("inventory held the provider guard", updates, deletes)
	}
	live, err := peer.ListOrphans(ctx, nil)
	if err != nil || len(live) != 1 {
		t.Fatal("fresh orphan inventory failed", err)
	}
	if attempted, err := peer.TryDestroyOrphan(ctx, live[0]); !attempted || err != nil {
		t.Fatal("verified orphan not removed", err)
	}
}

func TestOrphanSweepRechecksConcurrentAdmission(t *testing.T) {
	p := newLifecycleProvider(t)
	s, st, cfg, live := liveService(t, p)
	ctx := t.Context()
	const id = "just-admitted"
	if _, err := s.Create(ctx, lifecycleSpec(id)); err != nil {
		t.Fatal(err)
	}
	svc := service.New(s, st, cfg)
	observed, resume := make(chan struct{}), make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/sandboxes/guest-2" {
			close(observed)
			<-resume
		}
		p.serve(w, r)
	}))
	defer server.Close()
	api := s.client.apiOrigin
	var err error
	s.client.apiOrigin, err = url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan int, 1)
	go func() {
		n, err := svc.SweepOrphans(ctx)
		if err != nil {
			t.Error(err)
		}
		done <- n
	}()
	select {
	case <-observed:
	case <-time.After(3 * time.Second):
		close(resume)
		t.Fatal("missing orphan probe")
	}
	err = st.Create(ctx, &models.Sandbox{ID: id, Status: models.StatusCreating})
	close(resume)
	if n := <-done; err != nil || n != 0 {
		t.Fatal("deleted a concurrent admission", err, n)
	}
	s.client.apiOrigin = api
	if err := st.Delete(ctx, id); err != nil {
		t.Fatal(err)
	}
	if n, err := svc.SweepOrphans(ctx); err != nil || n != 1 {
		t.Fatal("failed to remove confirmed orphan", err, n)
	}
	if _, err := s.Get(ctx, live.ID); err != nil {
		t.Fatal("lost managed guest", err)
	}
}

func TestKnownLeaseRetainsLookupBudget(t *testing.T) {
	p := newLifecycleProvider(t)
	s := newManualMaintenanceGateway(t, p)
	ctx := t.Context()
	const id = "renewed"
	if _, err := s.Create(ctx, lifecycleSpec(id)); err != nil {
		t.Fatal(err)
	}
	if err := s.with(ctx, id, func(ctx context.Context, d *Driver) error {
		return s.opts.Cluster.RecordRenewal(ctx, d.entries[id].record.revision, 10*time.Second)
	}); err != nil {
		t.Fatal(err)
	}
	renewed := delayRenewal(t, p, s, 100*time.Millisecond)
	if _, err := s.maintainGuest(ctx, id, 10*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	select {
	case <-renewed:
	case <-time.After(time.Second):
		t.Fatal("previous successful renewal was ignored")
	}
}
