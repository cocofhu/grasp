package e2b

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"os"
	"testing"

	"sandbox-gateway/internal/cluster"
	"sandbox-gateway/internal/config"
	"sandbox-gateway/internal/database"
	"sandbox-gateway/internal/driver"
	"sandbox-gateway/internal/models"
	"sandbox-gateway/internal/service"
	"sandbox-gateway/internal/store"
)

// Open another pool of database connections and a separate Redis client.
// liveService provisions this test's private schema with dbtest.Postgres.
func takeoverPeer(t *testing.T, opts Options) (*Shared, *store.Store) {
	t.Helper()
	db, err := database.Open(config.DBConfig{Driver: "postgres", DSN: os.Getenv("SBGW_DB_DSN")})
	if err != nil {
		t.Fatal(err)
	}
	pg, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pg.Close() })
	coord, err := cluster.Open(pg, opts.OwnerID, os.Getenv("TEST_REDIS_URL"), "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(coord.Close)
	opts.Cluster = coord
	peer, err := NewUnstarted(opts)
	if err != nil {
		t.Fatal(err)
	}
	st := store.New(db)
	st.C = coord
	return peer, st
}

// Lose the response only after the HTTP fixture has applied the operation.
// DeadlineExceeded stops the bounded transport retry inside the first client.
func loseReply(t *testing.T, s *Shared, path string, status int) {
	t.Helper()
	s.client.http.Transport = controlRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		resp, err := http.DefaultTransport.RoundTrip(r)
		if err == nil && r.Method == http.MethodPost && r.URL.Path == path && resp.StatusCode == status {
			_ = resp.Body.Close()
			return nil, context.DeadlineExceeded
		}
		return resp, err
	})
}

func TestNativeTakeoverAfterLostReplies(t *testing.T) {
	ctx := t.Context()
	p := newLifecycleProvider(t)
	a, st, cfg, original := liveService(t, p)
	b, peerStore := takeoverPeer(t, a.opts)
	first, peer := service.New(a, st, cfg), service.New(b, peerStore, cfg)
	id := original.ID
	spec := lifecycleSpec(id)
	var err error
	spec.Env, err = original.Env()
	if err != nil {
		t.Fatal(err)
	}
	loseReply(t, a, "/sandboxes/guest-1/pause", http.StatusNoContent)
	if err := first.Stop(ctx, id, 1); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("expected lost pause 204", err)
	}
	peer.ReconcileOnStartup(ctx)
	if status, err := peer.Status(ctx, id); err != nil || status != driver.StatusPending {
		t.Fatal("a read completed an unconfirmed stop", status, err)
	}
	if row, err := peerStore.Get(ctx, id); err != nil || row.Status != models.StatusStopping {
		t.Fatal("lost release intent", err)
	}
	if err := peer.Stop(ctx, id, 1); err != nil {
		t.Fatal(err)
	}
	if status, err := first.Status(ctx, id); err != nil || status != driver.StatusStopped {
		t.Fatal("peer did not confirm the original release", status, err)
	}

	loseReply(t, b, "/sandboxes/guest-1/connect", http.StatusOK)
	if err := peer.StartPrepared(ctx, id, driver.StartOptions{}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("expected lost connect response", err)
	}
	first.ReconcileOnStartup(ctx)
	if status, err := first.Status(ctx, id); err != nil || status != driver.StatusPending || a.VerifyRunner(ctx, spec) {
		t.Fatal("running provider without refreshed credentials was admitted", status, err)
	}
	if _, err := a.RetryNativeResume(ctx, runnerSpec(id)); err == nil {
		t.Fatal("unrelated launch authorized a connect")
	}
	if err := first.StartPrepared(ctx, id, driver.StartOptions{}); err != nil {
		t.Fatal(err)
	}
	if row, err := peerStore.Get(ctx, id); err != nil || row.Status != models.StatusRunning ||
		row.EnvJSON != original.EnvJSON || !b.VerifyRunner(ctx, spec) {
		t.Fatal("native resume lost its Runner binding or private proxy access", err)
	}
	p.mu.Lock()
	if p.created != 1 || p.paused != 1 || p.connected != 2 || len(p.sandboxes) != 1 || p.snapshotCreateRequests != 0 {
		t.Errorf("created=%d pauses=%d connects=%d", p.created, p.paused, p.connected)
	}
	p.mu.Unlock()
	checkTakeoverCleanup(t, peer, a, p, id)
}

func TestLateSnapshotAndRestoreAcrossReplicas(t *testing.T) {
	ctx := t.Context()
	p := newLifecycleProvider(t)
	a, st, cfg, original := liveService(t, p)
	b, peerStore := takeoverPeer(t, a.opts)
	first, peer := service.New(a, st, cfg), service.New(b, peerStore, cfg)
	id := original.ID
	p.mu.Lock()
	p.snapshotPending = true
	p.mu.Unlock()
	if first.Stop(ctx, id, 2) == nil || peer.Stop(ctx, id, 2) == nil {
		t.Fatal("unfinished capture authorized source deletion")
	}
	p.mu.Lock()
	if p.snapshotCreateRequests != 1 || len(p.snapshots) != 1 || p.deleted != 0 {
		t.Error("pending capture was replayed or source was deleted")
	}
	for _, point := range p.snapshots {
		if point.SourceID != "guest-1" {
			t.Error("unexpected snapshot source")
		}
		point.Ready = true
	}
	p.mu.Unlock()
	if err := peer.Stop(ctx, id, 2); err != nil {
		t.Fatal(err)
	}
	loseReply(t, b, "/sandboxes", http.StatusCreated)
	if err := peer.StartPrepared(ctx, id, driver.StartOptions{}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("expected lost restore response", err)
	}
	pending, err := st.Get(ctx, id)
	if err != nil || pending.EnvJSON == original.EnvJSON {
		t.Fatal("new launch was not committed before dispatch", err)
	}
	p.mu.Lock()
	guest := p.sandboxes["guest-2"]
	delete(p.sandboxes, "guest-2")
	p.mu.Unlock()
	if first.StartPrepared(ctx, id, driver.StartOptions{}) == nil {
		t.Fatal("an empty inventory resolved an uncertain creation")
	}
	p.mu.Lock()
	p.sandboxes["guest-2"] = guest
	p.mu.Unlock()
	if a.StartSnapshot(ctx, runnerSpec(id)) == nil {
		t.Fatal("another generation adopted the delayed result")
	}
	if err := first.StartPrepared(ctx, id, driver.StartOptions{}); err != nil {
		t.Fatal(err)
	}
	row, err := peerStore.Get(ctx, id)
	if err != nil || row.Status != models.StatusRunning || row.EnvJSON != pending.EnvJSON {
		t.Fatal("restore changed its committed generation", err)
	}
	spec := lifecycleSpec(id)
	spec.Env, err = row.Env()
	if err != nil || !b.VerifyRunner(ctx, spec) {
		t.Fatal("new launch is not usable through the other replica", err)
	}
	p.mu.Lock()
	if p.created != 2 || len(p.sandboxes) != 1 || guest.Metadata[restoreLabel] == "" ||
		guest.TemplateID != "snapshot-1:default" || guest.Metadata[idLabel] != id {
		t.Error("late result duplicated or restored the wrong guest")
	}
	p.mu.Unlock()
	checkTakeoverCleanup(t, first, b, p, id)
}

func TestRejectedSnapshotRestoreCanStartAnotherGeneration(t *testing.T) {
	ctx := t.Context()
	p := newLifecycleProvider(t)
	a, st, cfg, original := liveService(t, p)
	b, other := takeoverPeer(t, a.opts)
	first, peer := service.New(a, st, cfg), service.New(b, other, cfg)
	id := original.ID
	if err := first.Stop(ctx, id, 2); err != nil {
		t.Fatal(err)
	}
	p.mu.Lock()
	p.createStatus = http.StatusForbidden
	p.mu.Unlock()
	if first.StartPrepared(ctx, id, driver.StartOptions{}) == nil {
		t.Fatal("explicit provider rejection was ignored")
	}
	failed, err := other.Get(ctx, id)
	if err != nil || failed.Status != models.StatusStopped {
		t.Fatal("rejection lost the stopped checkpoint", err)
	}
	p.mu.Lock()
	p.createStatus = 0
	p.mu.Unlock()
	if err := peer.StartPrepared(ctx, id, driver.StartOptions{}); err != nil {
		t.Fatal(err)
	}
	row, err := st.Get(ctx, id)
	if err != nil || row.EnvJSON == failed.EnvJSON || row.EnvJSON == original.EnvJSON {
		t.Fatal("new restore reused an old launch", err)
	}
	spec := lifecycleSpec(id)
	spec.Env, err = row.Env()
	if err != nil || !a.VerifyRunner(ctx, spec) {
		t.Fatal("new generation unavailable", err)
	}
	checkTakeoverCleanup(t, peer, a, p, id)
}

func checkTakeoverCleanup(t *testing.T, svc *service.SandboxService, other *Shared, p *lifecycleProvider, id string) {
	t.Helper()
	if err := svc.Destroy(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	if _, _, err := other.opts.Cluster.Read(t.Context(), "e2b/"+id); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("peer retained a completed journal", err)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.sandboxes) != 0 || len(p.snapshots) != 0 {
		t.Fatal("provider fixture retained an owned guest or snapshot")
	}
}
