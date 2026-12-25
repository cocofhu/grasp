package service

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"sandbox-gateway/internal/driver"
	"sandbox-gateway/internal/driver/fake"
	"sandbox-gateway/internal/models"

	"gorm.io/gorm"
)

type stalledPull struct {
	*fake.Driver
	entered chan struct{}
}

func (p *stalledPull) ImagePresent(context.Context, string) (bool, error) { return false, nil }
func (p *stalledPull) PullImage(ctx context.Context, _ string) error {
	close(p.entered)
	<-ctx.Done()
	return ctx.Err()
}

func TestInterruptedReinstallPreparation(t *testing.T) {
	for _, stage := range []string{"pull", "persist", "lost-commit"} {
		t.Run(stage, func(t *testing.T) {
			s, d, db := provisioningService(t)
			ctx := t.Context()
			sb, err := s.Create(ctx, CreateRequest{})
			if err != nil {
				t.Fatal(err)
			}
			waitSvcRunning(t, s, sb.ID)
			assertProvisioningFinished(t, s, sb.ID)
			before, err := s.Get(sb.ID)
			if err != nil {
				t.Fatal(err)
			}
			pull := &stalledPull{Driver: d, entered: make(chan struct{})}
			var rejected atomic.Bool
			if stage == "pull" {
				s.drv = pull
			} else {
				hook := db.Callback().Update().Before("gorm:update")
				if stage == "lost-commit" {
					hook = db.Callback().Update().After("gorm:commit_or_rollback_transaction")
				}
				if err := hook.Register("test:reject-replacement", func(tx *gorm.DB) {
					if v, ok := tx.Statement.Dest.(*models.Sandbox); ok && v.EnvJSON != before.EnvJSON && rejected.CompareAndSwap(false, true) {
						tx.AddError(errors.New("commit failed"))
					}
				}); err != nil {
					t.Fatal(err)
				}
			}
			if err := s.Reinstall(ctx, sb.ID, false); err != nil {
				t.Fatal(err)
			}
			if stage == "pull" {
				select {
				case <-pull.entered:
				case <-time.After(3 * time.Second):
					t.Fatal("image pull never started")
				}
				s.cancelWork()
			}
			if err := s.Drain(ctx); err != nil {
				t.Fatal(err)
			}
			if stage != "pull" && !rejected.Load() {
				t.Fatal("missing failed write")
			}
			peer := New(d, s.store, s.cfg)
			peer.ReconcileOnStartup(ctx)
			after, err := peer.Get(sb.ID)
			if err != nil {
				t.Fatal(err)
			}
			if after.Status != models.StatusRunning || !strings.Contains(after.Error, "reinstall") || after.EnvJSON != before.EnvJSON || after.SpecJSON != before.SpecJSON {
				t.Fatalf("preparation did not restore old workload and report failed reinstall: status=%q error=%q", after.Status, after.Error)
			}
			if _, _, called := d.LastReinstall(); called {
				t.Fatal("unexpected destructive replay")
			}
			if ticket, running, err := peer.PrepareFileStop(ctx, sb.ID); err != nil || !running || ticket == "" {
				t.Fatal("original guest cannot be saved", err)
			}
		})
	}
}

type uncertainProbe struct {
	*fake.Driver
	err error
}

func (p *uncertainProbe) Status(ctx context.Context, id string) (driver.Status, error) {
	if p.err != nil {
		return "", p.err
	}
	return p.Driver.Status(ctx, id)
}

func TestExpiredRecoveryRetriesUnknownProbe(t *testing.T) {
	s, d := sharedService(t)
	ctx := t.Context()
	s.cfg.FinalizeTimeout = 5 * time.Minute
	probe := &uncertainProbe{Driver: d, err: errors.New("transient lookup failure")}
	s.drv = probe
	sb := &models.Sandbox{ID: "recover", Status: models.StatusCreating, UpdatedAt: time.Now().Add(-10 * time.Minute)}
	if err := s.store.Create(ctx, sb); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Create(ctx, driver.Spec{ID: sb.ID}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{models.StatusCreating, models.StatusRunning} {
		s.ReconcileOnStartup(ctx)
		row, err := s.Get(sb.ID)
		if err != nil {
			t.Fatal(err)
		}
		if row.Status != want {
			t.Fatalf("want %s, got %s (%s)", want, row.Status, row.Error)
		}
		probe.err = nil
	}
}

type startingGuest struct {
	*fake.Driver
	started, release chan struct{}
}

func (d *startingGuest) Start(ctx context.Context, id string) error {
	if err := d.Driver.Start(ctx, id); err != nil {
		return err
	}
	close(d.started)
	select {
	case <-d.release:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func TestLocalStatusYieldsToStartPrepared(t *testing.T) {
	s, d, _ := provisioningService(t)
	ctx := t.Context()
	sb, err := s.Create(ctx, CreateRequest{})
	if err != nil {
		t.Fatal(err)
	}
	waitSvcRunning(t, s, sb.ID)
	assertProvisioningFinished(t, s, sb.ID)
	if err := d.Stop(ctx, sb.ID); err != nil {
		t.Fatal(err)
	}
	if st, err := s.Status(ctx, sb.ID); err != nil || st != driver.StatusStopped {
		t.Fatal(st, err)
	}
	g := &startingGuest{Driver: d, started: make(chan struct{}), release: make(chan struct{})}
	s.drv = g
	done := make(chan error, 1)
	go func() { done <- s.StartPrepared(ctx, sb.ID, driver.StartOptions{}) }()
	select {
	case <-g.started:
	case <-time.After(2 * time.Second):
		t.Fatal("start blocked")
	}
	read := make(chan error, 1)
	go func() {
		st, err := s.Status(ctx, sb.ID)
		if err == nil && st != driver.StatusRunning {
			err = errors.New("missing live observation")
		}
		read <- err
	}()
	select {
	case err := <-read:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(time.Second):
		t.Error("status blocked on start")
	}
	close(g.release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	waitSvcRunning(t, s, sb.ID)
}

func TestLocalLookupOutageBeyondReadinessDeadline(t *testing.T) {
	s, d, _ := provisioningService(t)
	ctx := t.Context()
	s.cfg.FinalizeTimeout = 75 * time.Millisecond
	probe := &uncertainProbe{Driver: d, err: errors.New("unavailable")}
	s.drv = probe
	sb, err := s.Create(ctx, CreateRequest{})
	if err != nil {
		t.Fatal(err)
	}
	assertProvisioningFinished(t, s, sb.ID)
	// The first deadline covers finalize, the next covers startup-style polling.
	s.RetryReinstallProbes(ctx)
	s.workers.Wait()
	current, err := s.Get(sb.ID)
	if err != nil || current.Status != models.StatusCreating {
		t.Fatal("temporary outage became terminal", err)
	}
	probe.err = nil
	s.RetryReinstallProbes(ctx)
	waitSvcRunning(t, s, sb.ID)
}

func TestUnsentRollbackChecksOperation(t *testing.T) {
	s, _, _ := provisioningService(t)
	ctx := t.Context()
	original, err := s.Create(ctx, CreateRequest{})
	if err != nil {
		t.Fatal(err)
	}
	waitSvcRunning(t, s, original.ID)
	assertProvisioningFinished(t, s, original.ID)
	current, err := s.Get(original.ID)
	if err != nil {
		t.Fatal(err)
	}
	spec, err := loadSpec(current)
	if err != nil {
		t.Fatal(err)
	}
	current.Status = models.StatusCreating
	if err := saveIntent(current, spec, &reinstallPreparation{ID: "other", PreviousStatus: models.StatusRunning}); err != nil {
		t.Fatal(err)
	}
	if err := s.store.Save(ctx, current); err != nil {
		t.Fatal(err)
	}
	old := *current
	s.cancelUnsent(ctx, &old, "earlier")
	s.retryProbes.Store(original.ID, "earlier")
	s.RetryReinstallProbes(ctx)
	after, err := s.Get(original.ID)
	if err != nil || after.Status != models.StatusCreating || !preparing(after, "other") {
		t.Fatal("stale worker reverted a newer preparation", err)
	}
}
