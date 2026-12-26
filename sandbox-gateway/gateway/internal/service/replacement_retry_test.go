package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"sandbox-gateway/internal/driver"
	kube "sandbox-gateway/internal/driver/kubernetes"
	"sandbox-gateway/internal/models"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	clientfake "k8s.io/client-go/kubernetes/fake"
	ktesting "k8s.io/client-go/testing"
)

// Commit a delayed API write between the next owner's inventory and its
// first durable checkpoint. No real-time scheduling is needed.
type onReplacementCheckpoint struct {
	*kube.Driver
	commit func() error
}

func (d onReplacementCheckpoint) ReinstallTracked(ctx context.Context, spec driver.Spec, keep bool, save func(driver.Spec) error) error {
	return d.Driver.ReinstallTracked(ctx, spec, keep, func(next driver.Spec) error {
		if d.commit != nil {
			if err := d.commit(); err != nil {
				return err
			}
			d.commit = nil
		}
		return save(next)
	})
}

func delayedReplacement(t *testing.T, resource string) (*SandboxService, *clientfake.Clientset, string, func() error) {
	t.Helper()
	ctx := t.Context()
	s, cs := recoveryCluster(t)
	sb, err := s.Create(ctx, CreateRequest{})
	if err != nil {
		t.Fatal(err)
	}
	waitSvcRunning(t, s, sb.ID)
	if resource == "secrets" {
		if err := cs.CoreV1().Secrets("sandboxes").Delete(ctx, "sbx-"+sb.ID+"-env", metav1.DeleteOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	var obj runtime.Object
	var gvr schema.GroupVersionResource
	cs.PrependReactor("create", resource, func(a ktesting.Action) (bool, runtime.Object, error) {
		if obj != nil {
			return false, nil, nil
		}
		gvr = a.GetResource()
		obj = a.(ktesting.CreateAction).GetObject().DeepCopyObject()
		meta := obj.(metav1.Object)
		meta.SetUID("delayed-first")
		meta.SetResourceVersion("17")
		if dep, ok := obj.(*appsv1.Deployment); ok {
			dep.Status.ReadyReplicas = 1
		}
		return true, nil, context.DeadlineExceeded
	})
	if err := s.Reinstall(ctx, sb.ID, resource != "persistentvolumeclaims"); err != nil {
		t.Fatal(err)
	}
	if err := s.Drain(ctx); err != nil || obj == nil {
		t.Fatal("missing delayed write", err)
	}
	row, err := s.Get(sb.ID)
	if err != nil || row.Status != models.StatusError || !pendingReinstall(row) {
		t.Fatal("first write was not left pending", err)
	}
	cs.ClearActions()
	return s, cs, sb.ID, func() error { return cs.Tracker().Create(gvr, obj, "sandboxes") }
}

func TestRepeatedReinstallAdoptsLateInventory(t *testing.T) {
	for _, resource := range []string{"deployments", "secrets", "persistentvolumeclaims"} {
		for _, when := range []string{"before-inventory", "during-checkpoint"} {
			t.Run(resource+"/"+when, func(t *testing.T) {
				ctx := t.Context()
				s, cs, id, commit := delayedReplacement(t, resource)
				d := onReplacementCheckpoint{Driver: s.drv.(*kube.Driver)}
				if when == "before-inventory" {
					if err := commit(); err != nil {
						t.Fatal(err)
					}
				} else {
					d.commit = commit
				}
				peer := New(d, s.store, s.cfg)
				if err := peer.Reinstall(ctx, id, resource != "persistentvolumeclaims"); err != nil {
					t.Fatal(err)
				}
				if err := peer.Drain(ctx); err != nil {
					t.Fatal(err)
				}
				row, err := s.Get(id)
				if err != nil || row.Status != models.StatusRunning || pendingReinstall(row) {
					t.Error("second replacement did not start", err)
				}
				secret, err := cs.CoreV1().Secrets("sandboxes").Get(ctx, "sbx-"+id+"-env", metav1.GetOptions{})
				if err != nil || mustBinding(t, row) != binding(secret.StringData) {
					t.Error("wrong replacement binding", err)
				}
				if err := New(s.drv, s.store, s.cfg).Destroy(ctx, id); err != nil {
					t.Error("second replacement stuck", err)
				}
				assertCleanupComplete(t, s, id)
			})
		}
	}
}

func TestPreviousWriteSurvivesFailedRemoval(t *testing.T) {
	ctx := t.Context()
	s, cs, id, commit := delayedReplacement(t, "deployments")
	conflict := false
	cs.PrependReactor("delete", "persistentvolumeclaims", func(a ktesting.Action) (bool, runtime.Object, error) {
		if conflict {
			return false, nil, nil
		}
		conflict = true
		return true, nil, apierrors.NewConflict(corev1.Resource("persistentvolumeclaims"), "volume", errors.New("changed"))
	})
	next := New(s.drv, s.store, s.cfg)
	if err := next.Reinstall(ctx, id, false); err != nil {
		t.Fatal(err)
	}
	if err := next.Drain(ctx); err != nil || !conflict {
		t.Fatal("missed volume conflict", err)
	}
	for _, a := range cs.Actions() {
		if a.Matches("create", "deployments") {
			t.Fatal("second create issued")
		}
	}
	owner := New(s.drv, s.store, s.cfg)
	if err := owner.Destroy(ctx, id); !errors.Is(err, ErrDeleteAwaitingCreate) {
		t.Error("retired earlier unconfirmed write", err)
	}
	if row, err := owner.Get(id); err != nil || row.Status != models.StatusDeleting {
		t.Error("lost deleting row", err)
	}
	if err := commit(); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		owner.ReconcileOnStartup(ctx)
	}
	assertCleanupComplete(t, s, id)
}

func TestPendingDeleteRemembersConfirmedWrite(t *testing.T) {
	ctx := t.Context()
	s, cs, id, commit := delayedReplacement(t, "deployments")
	if err := commit(); err != nil {
		t.Fatal(err)
	}
	failed := false
	cs.PrependReactor("delete", "persistentvolumeclaims", func(a ktesting.Action) (bool, runtime.Object, error) {
		if failed {
			return false, nil, nil
		}
		failed = true
		return true, nil, apierrors.NewServiceUnavailable("retry volume cleanup")
	})
	if err := New(s.drv, s.store, s.cfg).Destroy(ctx, id); !apierrors.IsServiceUnavailable(err) {
		t.Error("missing PVC error", err)
	}
	if _, err := cs.AppsV1().Deployments("sandboxes").Get(ctx, "sbx-"+id, metav1.GetOptions{}); !apierrors.IsNotFound(err) {
		t.Fatal("deployment not removed", err)
	}
	peer := New(s.drv, s.store, s.cfg)
	if err := peer.Destroy(ctx, id); err != nil {
		t.Error("waited for an already confirmed write", err)
	}
	for range 3 {
		peer.ReconcileOnStartup(ctx)
	}
	assertCleanupComplete(t, s, id)
}

func TestDeleteTracksAllReplacementGenerations(t *testing.T) {
	for _, mode := range []string{"first-late", "first-then-second", "second-then-first"} {
		t.Run(mode, func(t *testing.T) {
			ctx := t.Context()
			s, cs, id, first := delayedReplacement(t, "deployments")
			var second *appsv1.Deployment
			if mode != "first-late" {
				cs.PrependReactor("create", "deployments", func(a ktesting.Action) (bool, runtime.Object, error) {
					second = a.(ktesting.CreateAction).GetObject().(*appsv1.Deployment).DeepCopy()
					second.UID = "delayed-second"
					return true, nil, context.DeadlineExceeded
				})
			}
			peer := New(s.drv, s.store, s.cfg)
			if err := peer.Reinstall(ctx, id, true); err != nil {
				t.Fatal(err)
			}
			if err := peer.Drain(ctx); err != nil {
				t.Fatal(err)
			}
			row, err := s.Get(id)
			if err != nil || ((mode == "first-late") != (row.Status == models.StatusRunning)) {
				t.Fatal("wrong second rollout state", err)
			}
			cancel := func() {
				t.Helper()
				if err := New(s.drv, s.store, s.cfg).Destroy(ctx, id); !errors.Is(err, ErrDeleteAwaitingCreate) {
					t.Fatal("lost unconfirmed generation", err)
				}
			}
			cancel()
			final := first
			if mode != "first-late" {
				if second == nil {
					t.Fatal("missing second request")
				}
				late := func() error {
					return cs.Tracker().Create(appsv1.SchemeGroupVersion.WithResource("deployments"), second, "sandboxes")
				}
				if mode == "first-then-second" {
					late, final = first, late
				}
				if err := late(); err != nil {
					t.Fatal(err)
				}
				cancel()
			}
			if err := final(); err != nil {
				t.Fatal(err)
			}
			if err := New(s.drv, s.store, s.cfg).Destroy(ctx, id); err != nil {
				t.Fatal("failed final cleanup", err)
			}
			assertCleanupComplete(t, s, id)
		})
	}
}

func TestReplacementRetryRejectsForeignGeneration(t *testing.T) {
	ctx := t.Context()
	s, cs, id, commit := delayedReplacement(t, "deployments")
	if err := commit(); err != nil {
		t.Fatal(err)
	}
	deps := cs.AppsV1().Deployments("sandboxes")
	dep, err := deps.Get(ctx, "sbx-"+id, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	dep.Spec.Template.Annotations["sandbox-gateway.io/reinstall"] = "different-generation"
	dep.UID = "different-workload"
	if _, err := deps.Update(ctx, dep, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	cs.ClearActions()
	peer := New(s.drv, s.store, s.cfg)
	if err := peer.Reinstall(ctx, id, true); err != nil {
		t.Fatal(err)
	}
	if err := peer.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	if err := peer.Destroy(ctx, id); err == nil {
		t.Error("retired unrelated workload")
	}
	for _, a := range cs.Actions() {
		if a.GetVerb() == "delete" || a.GetVerb() == "update" || a.GetVerb() == "create" {
			t.Fatal("mutated unknown generation", a.GetVerb(), a.GetResource())
		}
	}
}

func TestReinstallExistingSecretAndRejection(t *testing.T) {
	const submitted = "test-only-secret-value"
	quota := apierrors.NewForbidden(corev1.Resource("secrets"), submitted, errors.New("exceeded quota: "+submitted))
	invalid := &apierrors.StatusError{ErrStatus: metav1.Status{Code: 422, Reason: metav1.StatusReasonInvalid, Message: submitted}}
	unknown := &apierrors.StatusError{ErrStatus: metav1.Status{Code: 403, Reason: submitted, Message: submitted}}
	for _, tc := range []struct {
		name  string
		cause error
		want  string
	}{
		{"quota", quota, "replacement write rejected for Secret (HTTP 403 Forbidden, quota exceeded)"},
		{"invalid", invalid, "replacement write rejected for Secret (HTTP 422 Invalid)"},
		{"unknown-reason", unknown, "replacement write rejected for Secret (HTTP 403)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkRejectedSecretUpdate(t, submitted, tc.cause, tc.want)
		})
	}
	t.Run("untyped", func(t *testing.T) {
		err := errors.Join(driver.ErrReplacementRejected, errors.New(submitted))
		if replacementRejectionMessage(err) != driver.ErrReplacementRejected.Error() {
			t.Fatal("published an untrusted error wrapper")
		}
	})
}

func checkRejectedSecretUpdate(t *testing.T, submitted string, cause error, want string) {
	t.Helper()
	ctx := t.Context()
	s, cs := recoveryCluster(t)
	sb, err := s.Create(ctx, CreateRequest{Env: map[string]string{"EXAMPLE": submitted}})
	if err != nil {
		t.Fatal(err)
	}
	waitSvcRunning(t, s, sb.ID)
	cs.ClearActions()
	cs.PrependReactor("update", "secrets", func(a ktesting.Action) (bool, runtime.Object, error) {
		sec := a.(ktesting.UpdateAction).GetObject().(*corev1.Secret)
		if sec.UID != "original-secrets" || sec.StringData["EXAMPLE"] != submitted {
			t.Error("expected a conditional update of the existing Secret")
		}
		return true, nil, cause
	})
	if err := s.Reinstall(ctx, sb.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := s.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	peer := recoveryReplica(t, s, cs, replicaStore(t))
	peer.ReconcileOnStartup(ctx)
	row, err := peer.Poll(ctx, sb.ID)
	if err != nil {
		t.Fatal(err)
	}
	if row.Status != models.StatusError || row.Error != want {
		t.Fatalf("expected persisted rejection %q, got %q", want, row.Error)
	}
	spec, err := loadSpec(row)
	if err != nil || spec.ReinstallID == "" || spec.Previous == nil || spec.Previous.Completed == nil ||
		spec.Previous.Completed.ReinstallID != spec.ReinstallID {
		t.Fatal("rejection did not settle the dispatched operation", err)
	}
	checkRejectedSecretWrites(t, cs.Actions())
	if err := peer.Destroy(ctx, sb.ID); err != nil {
		t.Fatal("unexpected wait after rejection", err)
	}
	assertCleanupComplete(t, peer, sb.ID)
}

func checkRejectedSecretWrites(t *testing.T, actions []ktesting.Action) {
	t.Helper()
	updates := 0
	for _, action := range actions {
		switch {
		case action.Matches("update", "secrets"):
			updates++
		case action.GetVerb() == "create" || action.GetVerb() == "update":
			t.Fatal("unexpected write", action.GetVerb(), action.GetResource())
		}
	}
	if updates != 1 {
		t.Fatalf("got %d Secret updates, want one", updates)
	}
}

func TestColdRestoreRetainsEarlierReinstall(t *testing.T) {
	for _, mode := range []string{"ready", "rejected", "repaired"} {
		t.Run(mode, func(t *testing.T) { checkRestoreCleanup(t, mode) })
	}
}

func checkRestoreCleanup(t *testing.T, mode string) {
	t.Helper()
	ctx := t.Context()
	s, cs, id, commit := delayedReplacement(t, "deployments")
	next := New(s.drv, s.store, s.cfg)
	if err := next.Reinstall(ctx, id, true); err != nil {
		t.Fatal(err)
	}
	waitSvcRunning(t, next, id)
	ticket, active, err := next.PrepareFileStop(ctx, id)
	if err != nil || !active {
		t.Fatal(err)
	}
	if err := next.ConfirmFileStop(ctx, id, 1, ticket); err != nil {
		t.Fatal(err)
	}
	rejected := mode == "rejected"
	if rejected {
		cs.PrependReactor("create", "deployments", func(ktesting.Action) (bool, runtime.Object, error) {
			return true, nil, apierrors.NewBadRequest("restore denied")
		})
	} else if mode == "repaired" {
		first := true
		cs.PrependReactor("create", "deployments", func(a ktesting.Action) (bool, runtime.Object, error) {
			if !first {
				return false, nil, nil
			}
			first = false
			obj := a.(ktesting.CreateAction).GetObject().(*appsv1.Deployment)
			obj.UID, obj.ResourceVersion = "unready", "8"
			return true, obj, cs.Tracker().Create(a.GetResource(), obj, "sandboxes")
		})
	}
	start := func() {
		t.Helper()
		if err := next.StartPrepared(ctx, id, driver.StartOptions{}); err != nil {
			t.Fatal(err)
		}
		if err := next.Drain(ctx); err != nil {
			t.Fatal(err)
		}
	}
	start()
	if mode == "repaired" {
		next.cfg.FinalizeTimeout = time.Nanosecond
		if row, err := next.Poll(ctx, id); err != nil || row.Status != models.StatusError {
			t.Fatal("no pending repair", err)
		}
		next = New(s.drv, s.store, s.cfg)
		start()
	}
	row, err := s.Get(id)
	if err != nil || row.WorkloadReleased != rejected || pendingCreate(row) {
		t.Fatal("unexpected cold restore state", err)
	}
	if (rejected && row.Status != models.StatusError) || (!rejected && row.Status != models.StatusRunning) {
		t.Fatal("unexpected cold restore result", row.Status)
	}
	peer := New(s.drv, s.store, s.cfg)
	if err := peer.Destroy(ctx, id); !errors.Is(err, ErrDeleteAwaitingCreate) {
		t.Fatal("lost the active restore or the earlier write", err)
	}
	if err := commit(); err != nil {
		t.Fatal(err)
	}
	peer.ReconcileOnStartup(ctx)
	assertCleanupComplete(t, s, id)
}
