package e2b

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// Exercise both ends of the queue. Each guest needs two requests to
// complete a renewal. No paused or cached guests dilute the running count.
func TestActiveQueueAllowsSerialRenewal(t *testing.T) {
	testSlowQueue(t, false, 0)
}

func TestUniformlySlowActiveQueue(t *testing.T) {
	testSlowQueue(t, true, 0)
}

func TestStalledHeadDoesNotTruncateHealthyRenewals(t *testing.T) {
	testSlowQueue(t, true, renewalWorkers)
}

func TestThreeStalledBatchesAllowFreshLeases(t *testing.T) {
	testSlowQueue(t, true, 3*renewalWorkers)
}

func TestPostTimeoutDoesNotDisplaceShortLookups(t *testing.T) {
	testRenewalQueue(t, true, 5*renewalWorkers, http.MethodPost)
}

func testSlowQueue(t *testing.T, all bool, blocked int) {
	t.Helper()
	testRenewalQueue(t, all, blocked, http.MethodGet)
}

func testRenewalQueue(t *testing.T, all bool, blocked int, method string) {
	t.Helper()
	p := newLifecycleProvider(t)
	s := newManualMaintenanceGateway(t, p)
	s.opts.RenewInterval = 10 * time.Second
	for i := range 80 {
		if _, err := s.Create(t.Context(), lifecycleSpec(fmt.Sprintf("live-%02d", i))); err != nil {
			t.Fatal(err)
		}
	}
	renewed := make(chan string, 160)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/sandboxes/"), "/timeout")
		for i := 1; i <= blocked; i++ {
			if id == fmt.Sprintf("guest-%d", i) {
				if r.Method != method {
					p.serve(w, r)
					return
				}
				_, _ = io.Copy(io.Discard, r.Body)
				<-r.Context().Done()
				return
			}
		}
		if all || id == "guest-80" || id == "guest-1" {
			body, err := io.ReadAll(r.Body)
			if err != nil {
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(body))
			delay := 600 * time.Millisecond
			if blocked > renewalWorkers {
				delay = 900 * time.Millisecond
				if r.Method == http.MethodPost {
					delay = 300 * time.Millisecond
				}
			}
			select {
			case <-r.Context().Done():
				return
			case <-time.After(delay):
			}
			p.serve(w, r)
			if r.Context().Err() == nil && strings.HasSuffix(r.URL.Path, "/timeout") {
				renewed <- id
			}
			return
		}
		p.serve(w, r)
	}))
	defer server.Close()
	var err error
	s.client.apiOrigin, err = url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); s.maintain(ctx) }()
	defer func() { cancel(); <-done }()
	wait := map[string]bool{"guest-1": true, "guest-80": true}
	limit := 4 * time.Second
	if all {
		clear(wait)
		for i := blocked + 1; i <= 80; i++ {
			wait[fmt.Sprintf("guest-%d", i)] = true
		}
		limit = 23 * time.Second
		if blocked > renewalWorkers {
			limit = 29 * time.Second
		}
	}
	deadline := time.After(limit)
	for len(wait) > 0 {
		select {
		case id := <-renewed:
			delete(wait, id)
		case <-deadline:
			t.Fatalf("active guests missed renewal: %v", wait)
		}
	}
}

func TestCleanupAdvancesPastRetainedSnapshots(t *testing.T) {
	p := newLifecycleProvider(t)
	s := newManualMaintenanceGateway(t, p)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	const last = "z-interrupted"
	for i := range 25 {
		id := fmt.Sprintf("paused-%02d", i)
		if i == 24 {
			id = last
		}
		if _, err := s.Create(ctx, lifecycleSpec(id)); err != nil {
			t.Fatal(err)
		}
		if err := s.with(ctx, id, func(_ context.Context, d *Driver) error {
			r := &d.entries[id].record
			if id == last {
				r.Phase = "creating"
			} else {
				r.Phase = "paused"
				r.Provider.TemplateID = "base"
				r.RecoveryPoints = []recoveryPoint{{Name: "grasp-base", ID: "base", SourceID: r.Provider.ID, Deleting: true}}
			}
			return d.save(r)
		}); err != nil {
			t.Fatal(err)
		}
	}
	removed := make(chan struct{}, 1)
	p.mu.Lock()
	p.beforeRequest = func(r *http.Request) {
		if r.Method == http.MethodDelete && r.URL.Path == "/sandboxes/guest-25" {
			select {
			case removed <- struct{}{}:
			default:
			}
		}
	}
	p.mu.Unlock()
	done := make(chan struct{})
	go func() { defer close(done); s.maintain(ctx) }()
	defer func() { cancel(); <-done }()
	select {
	case <-removed:
	case <-time.After(3 * time.Second):
		t.Fatal("cleanup skipped the interrupted guest behind retained snapshots")
	}
}

func TestQueuedRenewalKeepsRetryWindow(t *testing.T) {
	s := &Shared{opts: Options{Lease: 30 * time.Second, RenewInterval: 10 * time.Second}}
	const total = 80
	var elapsed time.Duration
	for index := 0; index < total; index += renewalWorkers {
		// Every worker in the preceding batch waited for its full timeout.
		budget := s.queuedBudget(total, index, elapsed)
		if budget <= 0 || budget > 3*time.Second {
			t.Fatalf("invalid allowance %s at %d", budget, index)
		}
		elapsed += budget
	}
	if elapsed > 10*time.Second+time.Microsecond {
		t.Fatal("no time for a second pass", elapsed)
	}
	if got := s.queuedBudget(total, total-1, 500*time.Millisecond); got != 3*time.Second {
		t.Fatalf("fast queue left only %s", got)
	}
}

func TestRenewalOrderTracksJournalRevisions(t *testing.T) {
	p := newLifecycleProvider(t)
	s := newManualMaintenanceGateway(t, p)
	peer, err := NewUnstarted(s.opts)
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	for _, id := range []string{"a", "z"} {
		if _, err := s.Create(ctx, lifecycleSpec(id)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.maintainGuest(ctx, "a", time.Second); err != nil {
		t.Fatal(err)
	}
	assertFirst := func(want string) {
		t.Helper()
		ids, _, err := peer.maintenancePlan(ctx)
		if err != nil || len(ids) != 2 || ids[0] != want {
			t.Fatalf("want %s first, got %v (%v)", want, ids, err)
		}
	}
	assertFirst("z")
	if _, err := s.maintainGuest(ctx, "z", time.Second); err != nil {
		t.Fatal(err)
	}
	if err := s.Reinstall(ctx, lifecycleSpec("a"), false); err != nil {
		t.Fatal(err)
	}
	assertFirst("a")
	if _, err := peer.maintainGuest(ctx, "a", time.Second); err != nil {
		t.Fatal(err)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.renewed != 3 {
		t.Fatal("new generation inherited a previous renewal")
	}
}

func TestRenewalTiesRotateAcrossPasses(t *testing.T) {
	s := newManualMaintenanceGateway(t, newLifecycleProvider(t))
	ctx := t.Context()
	for i := range 2*renewalWorkers + 1 {
		if _, err := s.Create(ctx, lifecycleSpec(fmt.Sprintf("queued-%02d", i))); err != nil {
			t.Fatal(err)
		}
	}
	seen := map[string]bool{}
	for range 3 {
		ids, _, err := s.maintenancePlan(ctx)
		if err != nil || len(ids) != 2*renewalWorkers+1 {
			t.Fatal("incomplete inventory", err)
		}
		for _, id := range ids[:renewalWorkers] {
			seen[id] = true
		}
	}
	if len(seen) != 2*renewalWorkers+1 {
		t.Fatal("equal deadlines left some guests without a full attempt")
	}
}
