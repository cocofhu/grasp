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
	"sandbox-gateway/internal/store"

	appsv1 "k8s.io/api/apps/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	ktesting "k8s.io/client-go/testing"
)

func TestTimedOutAllocation(t *testing.T) {
	for _, mode := range []string{"ordinary", "cold", "cold-retry", "cancel", "absent"} {
		t.Run(mode, func(t *testing.T) {
			cold := strings.HasPrefix(mode, "cold")
			s, _ := sharedService(t)
			ctx := t.Context()
			cs, d := poolCluster("original")
			s.drv = d
			s.cfg.Pool.Target = d.Target()
			if err := s.cfg.Pool.ValidateStore(ctx, s.store); err != nil {
				t.Fatal(err)
			}
			var late *appsv1.Deployment
			var calls int
			var originalID string
			cs.PrependReactor("create", "deployments", func(a ktesting.Action) (bool, runtime.Object, error) {
				dep := a.(ktesting.CreateAction).GetObject().(*appsv1.Deployment)
				dep.Status.ReadyReplicas = 1
				calls++
				if mode == "cold-retry" && calls == 3 {
					return false, nil, nil
				}
				if cold && calls == 1 {
					originalID = dep.Spec.Template.Annotations["sandbox-gateway.io/create"]
					return false, nil, nil
				}
				late = dep.DeepCopy()
				return true, nil, context.DeadlineExceeded
			})
			sb, err := s.Create(ctx, CreateRequest{})
			if err != nil {
				t.Fatal(err)
			}
			wantCalls := 1
			if cold {
				waitSvcRunning(t, s, sb.ID)
				ticket, active, err := s.PrepareFileStop(ctx, sb.ID)
				if err != nil || !active {
					t.Fatal("prepare", err)
				}
				if err := s.ConfirmFileStop(ctx, sb.ID, 1, ticket); err != nil {
					t.Fatal(err)
				}
				if err := s.StartPrepared(ctx, sb.ID, driver.StartOptions{}); err != nil {
					t.Fatal(err)
				}
				wantCalls++
			}
			if err := s.Drain(ctx); err != nil {
				t.Fatal(err)
			}
			if late == nil {
				t.Fatal("did not attempt allocation")
			}
			peer := New(d, s.store, s.cfg)
			row, err := peer.Poll(ctx, sb.ID)
			if err != nil || row.Status != models.StatusCreating || row.WorkloadReleased != cold || !pendingCreate(row) {
				t.Error("allocation was not left pollable", err)
			}
			if id := late.Spec.Template.Annotations["sandbox-gateway.io/create"]; id == "" || id == originalID {
				t.Error("missing fresh operation ID")
			}
			if mode == "cold-retry" {
				peer.cfg.FinalizeTimeout = time.Nanosecond
				row, err := peer.Poll(ctx, sb.ID)
				if err != nil || !row.WorkloadReleased || row.Status != models.StatusError {
					t.Fatal("lost archive after timeout", err)
				}
				peer.cfg.FinalizeTimeout = s.cfg.FinalizeTimeout
				if err := peer.StartPrepared(ctx, sb.ID, driver.StartOptions{}); err != nil {
					t.Fatal(err)
				}
				if err := peer.Drain(ctx); err != nil {
					t.Fatal(err)
				}
				row, err = peer.Poll(ctx, sb.ID)
				if err != nil || row.WorkloadReleased || row.Status != models.StatusRunning || calls != 3 {
					t.Fatal("could not explicitly retry absent restore", err)
				}
				return
			}
			if mode == "ordinary" {
				guard, err := peer.acquire(ctx, sb.ID, true)
				if err != nil {
					t.Fatal(err)
				}
				row, err := peer.Poll(ctx, sb.ID)
				guard.Release()
				if err != nil || row.Status != models.StatusCreating {
					t.Fatal("busy owner lost control", err)
				}
			}
			if mode == "cancel" || mode == "absent" {
				for range 2 {
					if err := peer.Destroy(ctx, sb.ID); err == nil {
						t.Error("confirmed cleanup before create settled")
					}
				}
				if r, err := peer.Get(sb.ID); err != nil || r.Status != models.StatusDeleting {
					t.Fatal("lost cleanup intent", err)
				}
				if mode == "absent" {
					peer.cfg.FinalizeTimeout = time.Nanosecond
					peer.ReconcileOnStartup(ctx)
					if _, err := peer.Get(sb.ID); !errors.Is(err, store.ErrNotFound) {
						t.Fatal("never retired missing allocation", err)
					}
					return
				}
			}
			peer.ReconcileOnStartup(ctx)
			if err := cs.Tracker().Create(appsv1.SchemeGroupVersion.WithResource("deployments"), late, "sandboxes"); err != nil {
				t.Fatal(err)
			}
			if mode == "ordinary" {
				if row, err := peer.Poll(ctx, sb.ID); err != nil || row.Status != models.StatusRunning {
					t.Fatal("poll missed commit", err)
				}
			}
			for range 3 {
				peer.ReconcileOnStartup(ctx)
			}
			if calls != wantCalls {
				t.Fatal("replayed create", calls)
			}
			cur, err := peer.Get(sb.ID)
			if mode == "cancel" {
				if !errors.Is(err, store.ErrNotFound) {
					t.Error("cancelled record still present", err)
				}
				if _, err := cs.AppsV1().Deployments("sandboxes").Get(ctx, late.Name, metav1.GetOptions{}); err == nil {
					t.Error("orphaned late deployment")
				}
				return
			}
			if err != nil || cur.WorkloadReleased || cur.Status != models.StatusRunning || cur.Error != "" || pendingCreate(cur) {
				t.Fatal("late allocation did not register", err)
			}
		})
	}
}

type interruptedDeletes struct {
	*fake.Driver
	stop   context.CancelFunc
	visits []string
}

func (d *interruptedDeletes) Destroy(ctx context.Context, id string) error {
	d.visits = append(d.visits, id)
	if id == "a" {
		return d.Driver.Destroy(ctx, id)
	}
	if len(d.visits)%6 == 0 {
		d.stop()
	}
	return errors.New("still deleting")
}

func TestLocalDeleteCursorContinuesAcrossTicks(t *testing.T) {
	s, base, _ := provisioningService(t)
	d := &interruptedDeletes{Driver: base}
	s.drv = d
	ctx := t.Context()
	for _, id := range []string{"a", "b", "c", "d", "e", "f", "g"} {
		base.SeedOrphan(id, time.Now())
		if err := s.store.Create(ctx, &models.Sandbox{ID: id, Name: id, Status: models.StatusDeleting}); err != nil {
			t.Fatal(err)
		}
	}
	for i := range 3 {
		scan, stop := context.WithCancel(ctx)
		d.stop = stop
		if i == 0 {
			s.ReconcileOnStartup(scan)
		} else {
			s.RetryReinstallProbes(scan)
		}
		stop()
	}
	if len(d.visits) < 8 || d.visits[6] != "a" || d.visits[7] != "g" {
		t.Error("failed to resume and wrap", d.visits)
	}
	if _, err := s.Get("a"); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("tail guest was starved", err)
	}
}

type retainedStart struct {
	*fake.Driver
	starts atomic.Int32
}

func (d *retainedStart) Start(ctx context.Context, id string) error {
	d.starts.Add(1)
	return d.Driver.Start(ctx, id)
}
func TestLocalRetryAfterRetainedStartReadError(t *testing.T) {
	s, base, db := provisioningService(t)
	d := &retainedStart{Driver: base}
	s.drv = d
	ctx := t.Context()
	sb, err := s.Create(ctx, CreateRequest{})
	if err != nil {
		t.Fatal(err)
	}
	assertProvisioningFinished(t, s, sb.ID)
	if err := d.Stop(ctx, sb.ID); err != nil {
		t.Fatal(err)
	}
	if st, err := s.Status(ctx, sb.ID); err != nil || st != driver.StatusStopped {
		t.Fatal(st, err)
	}
	failFirstQuery(t, db, func() bool { return d.starts.Load() > 0 })
	if err := s.StartPrepared(ctx, sb.ID, driver.StartOptions{}); err != nil {
		t.Fatal(err)
	}
	assertProvisioningFinished(t, s, sb.ID)
	if row, err := s.Get(sb.ID); err != nil || row.Status != models.StatusCreating {
		t.Fatal("expected interrupted handoff", err)
	}
	for range 3 {
		s.RetryReinstallProbes(ctx)
	}
	if row, err := s.Get(sb.ID); err != nil || row.Status != models.StatusRunning || d.starts.Load() != 1 {
		t.Error("did not recover exactly once", err)
	}
}

func TestDefiniteCreateFailureDoesNotPoll(t *testing.T) {
	s, _, _ := provisioningService(t)
	ctx := t.Context()
	cs, d := poolCluster("original")
	s.drv = d
	s.cfg.Pool.Target = d.Target()
	if err := s.cfg.Pool.ValidateStore(ctx, s.store); err != nil {
		t.Fatal(err)
	}
	cs.PrependReactor("create", "persistentvolumeclaims", func(ktesting.Action) (bool, runtime.Object, error) {
		return true, nil, errors.New("volume request rejected")
	})
	sb, err := s.Create(ctx, CreateRequest{})
	if err != nil {
		t.Fatal(err)
	}
	assertProvisioningFinished(t, s, sb.ID)
	row, err := s.Poll(ctx, sb.ID)
	if err != nil || row.Status != models.StatusError || pendingCreate(row) || !strings.Contains(row.Error, "volume request rejected") {
		t.Fatal("hid definite create failure", err)
	}
	if err := s.Destroy(ctx, sb.ID); err != nil {
		t.Fatal("definite failure waited for a commit", err)
	}
	if _, err := s.Poll(ctx, sb.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("failed allocation still tracked", err)
	}
}
