package service

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"sandbox-gateway/internal/driver"
	"sandbox-gateway/internal/models"
)

func fixtureReader(t *testing.T, svc *SandboxService, revoked *atomic.Bool) {
	t.Helper()
	reader := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+testBatch().Token || (revoked != nil && revoked.Load()) {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		body := "RT"
		if strings.HasSuffix(r.URL.Path, testBatch().Files[0].Digest) {
			body = "G"
		}
		w.Header().Set("Content-Length", fmt.Sprint(len(body)))
		if r.Method == http.MethodGet {
			_, _ = w.Write([]byte(body))
		}
	}))
	t.Cleanup(reader.Close)
	poolDelivery(t, svc, "https://pool.invalid", reader.URL)
}

type delayedStart struct {
	*preparingDriver
	entered chan struct{}
	release chan struct{}
	starts  atomic.Int32
	lost    bool
}

func (d *delayedStart) Start(ctx context.Context, id string) error {
	if d.starts.Add(1) != 1 {
		return errors.New("replayed start")
	}
	if err := d.preparingDriver.Start(ctx, id); err != nil {
		return err
	}
	close(d.entered)
	select {
	case <-d.release:
	case <-ctx.Done():
		return ctx.Err()
	}
	if d.lost {
		return context.DeadlineExceeded
	}
	return nil
}

func persistPause(t *testing.T, s *SandboxService, id string) {
	t.Helper()
	if err := s.drv.Stop(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	if state, err := s.Status(t.Context(), id); err != nil || state != driver.StatusStopped {
		t.Fatal(state, err)
	}
	row, err := s.Get(id)
	if err != nil || row.Status != models.StatusStopped || row.WorkloadReleased {
		t.Fatal("pause was not persisted", err)
	}
}

func TestRetainedTicketBeforeProviderReply(t *testing.T) {
	for _, lost := range []bool{false, true} {
		t.Run(fmt.Sprintf("lost=%v", lost), func(t *testing.T) {
			svc, drv, st := testService(t)
			fixtureReader(t, svc, nil)
			sb, err := svc.Create(t.Context(), CreateRequest{Bootstrap: testBatch()})
			if err != nil {
				t.Fatal(err)
			}
			waitSvcRunning(t, svc, sb.ID)
			original := drv.LastCreate().Env
			persistPause(t, svc, sb.ID)
			d := &delayedStart{preparingDriver: &preparingDriver{Driver: drv}, entered: make(chan struct{}), release: make(chan struct{}), lost: lost}
			svc.drv = d
			b := testBatch()
			b.Files = b.Files[1:]
			b.Files[0].Digest = fmt.Sprintf("%x", sha256.Sum256([]byte("RT")))
			opts := driver.StartOptions{Bootstrap: b}
			peer := New(d, st, svc.cfg)
			done := make(chan error, 1)
			go func() { done <- svc.StartPrepared(t.Context(), sb.ID, opts) }()
			select {
			case <-d.entered:
			case err := <-done:
				t.Fatal("start not dispatched", err)
			case <-time.After(5 * time.Second):
				t.Fatal("driver timed out")
			}
			check := func() {
				route, auth := d.options.RuntimeURL, d.options.RuntimeHeaders
				if bootRequest(peer, original["GRASP_RUNTIME_URL"], original["SANDBOX_INJECT_HEADERS"]).Code != 401 {
					t.Error("old ticket survived")
				}
				if bootRequest(peer, route, auth).Code != 200 {
					t.Error("retained manifest unavailable")
				}
				if w := bootRequest(peer, route+"/runtime/"+b.Files[0].Digest, auth); w.Code != 200 || w.Body.String() != "RT" {
					t.Error("wrong runtime", w.Code)
				}
			}
			check()
			close(d.release)
			if err := <-done; errors.Is(err, context.DeadlineExceeded) != lost || (!lost && err != nil) {
				t.Fatal(err)
			}
			waitSvcRunning(t, svc, sb.ID)
			check()
			if err := peer.StartPrepared(t.Context(), sb.ID, opts); err != nil || d.starts.Load() != 1 {
				t.Fatal("replayed provider start", err)
			}
			check()
		})
	}
}

func TestReinstallPreparationRetainsOriginalAuthorization(t *testing.T) {
	svc, drv, _ := testService(t)
	var revoked atomic.Bool
	fixtureReader(t, svc, &revoked)
	sb, err := svc.Create(t.Context(), CreateRequest{Bootstrap: testBatch()})
	if err != nil {
		t.Fatal(err)
	}
	waitSvcRunning(t, svc, sb.ID)
	old := drv.LastCreate().Env
	check := func() {
		if bootRequest(svc, old["GRASP_RUNTIME_URL"], old["SANDBOX_INJECT_HEADERS"]).Code != 200 {
			t.Fatal("lost original manifest")
		}
		if _, _, sent := drv.LastReinstall(); sent {
			t.Fatal("destructive reinstall reached driver")
		}
	}
	check()
	failing := &pullGateDriver{Driver: drv, pullErr: errors.New("pull failed")}
	svc.drv = failing
	if err := svc.Reinstall(t.Context(), sb.ID, false); err != nil {
		t.Fatal(err)
	}
	assertProvisioningFinished(t, svc, sb.ID)
	waitSvcRunning(t, svc, sb.ID)
	check()
	svc.drv = drv
	revoked.Store(true)
	if err := svc.Reinstall(t.Context(), sb.ID, false); err != nil {
		t.Fatal(err)
	}
	assertProvisioningFinished(t, svc, sb.ID)
	waitSvcRunning(t, svc, sb.ID)
	check()
	revoked.Store(false)
	if err := svc.Reinstall(t.Context(), sb.ID, false); err != nil {
		t.Fatal(err)
	}
	assertProvisioningFinished(t, svc, sb.ID)
	if _, _, sent := drv.LastReinstall(); !sent {
		t.Fatal("retry failed")
	}
}

func TestReinstallAfterRetainedStartUsesOnlyCompleteBatch(t *testing.T) {
	for _, snapshot := range []bool{true, false} {
		t.Run(fmt.Sprintf("snapshot=%v", snapshot), func(t *testing.T) {
			svc, drv, _ := testService(t)
			fixtureReader(t, svc, nil)
			sb, err := svc.Create(t.Context(), CreateRequest{Bootstrap: testBatch()})
			if err != nil {
				t.Fatal(err)
			}
			waitSvcRunning(t, svc, sb.ID)
			original := drv.LastCreate().Env
			persistPause(t, svc, sb.ID)
			if !snapshot {
				svc.drv = &preparingDriver{Driver: drv}
			}
			b := testBatch()
			b.Files = b.Files[1:]
			b.Grant = "2.runtime-only"
			if err := svc.StartPrepared(t.Context(), sb.ID, driver.StartOptions{Bootstrap: b}); err != nil {
				t.Fatal(err)
			}
			waitSvcRunning(t, svc, sb.ID)
			if bootRequest(svc, original["GRASP_RUNTIME_URL"], original["SANDBOX_INJECT_HEADERS"]).Code != 401 {
				t.Fatal("old ticket still active")
			}
			if err := svc.Reinstall(t.Context(), sb.ID, false); err != nil {
				t.Fatal(err)
			}
			assertProvisioningFinished(t, svc, sb.ID)
			spec, _, sent := drv.LastReinstall()
			if !sent || !receivedBoot(spec.Env) {
				t.Fatal("did not reinstall a full batch")
			}
			grant, err := svc.cfg.Pool.openBoot(*spec)
			if err != nil || grant.Inputs.Grant != testBatch().Grant {
				t.Fatal("mixed grants", err)
			}
		})
	}
}

func TestReinstallRejectsUnavailableCompleteBatch(t *testing.T) {
	for _, kind := range []string{"missing", "runtime-only", "expired"} {
		t.Run(kind, func(t *testing.T) {
			svc, drv, st := testService(t)
			fixtureReader(t, svc, nil)
			sb, err := svc.Create(t.Context(), CreateRequest{Bootstrap: testBatch()})
			if err != nil {
				t.Fatal(err)
			}
			waitSvcRunning(t, svc, sb.ID)
			row, err := svc.Get(sb.ID)
			if err != nil {
				t.Fatal(err)
			}
			spec, err := svc.specForStart(row)
			if err != nil {
				t.Fatal(err)
			}
			grant, err := svc.cfg.Pool.openBoot(spec)
			if err != nil {
				t.Fatal(err)
			}
			switch kind {
			case "missing":
				spec.Bootstrap = ""
				delete(spec.Env, "GRASP_RUNTIME_URL")
				delete(spec.Env, "SANDBOX_INJECT_HEADERS")
			case "runtime-only", "expired":
				grant.Inputs.Files = grant.Inputs.Files[1:]
				if kind == "expired" {
					grant.Full = testBatch()
					grant.Full.Until = time.Now().Add(-time.Minute)
				}
				if err := svc.cfg.Pool.sealBoot(&spec, grant); err != nil {
					t.Fatal(err)
				}
			}
			row.SetEnv(spec.Env)
			if err := saveSpec(row, spec); err != nil {
				t.Fatal(err)
			}
			if err := st.Save(t.Context(), row); err != nil {
				t.Fatal(err)
			}
			if err := svc.Reinstall(t.Context(), sb.ID, false); !errors.Is(err, ErrReinstallRejected) {
				t.Fatal("accepted unavailable batch", err)
			}
			after, err := svc.Get(sb.ID)
			if err != nil || after.EnvJSON != row.EnvJSON || after.SpecJSON != row.SpecJSON || after.Status != models.StatusRunning {
				t.Fatal("changed original", err)
			}
			if _, _, sent := drv.LastReinstall(); sent {
				t.Fatal("driver reached")
			}
		})
	}
}
