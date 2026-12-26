package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"sandbox-gateway/internal/models"
	"sandbox-gateway/internal/store"

	"gorm.io/gorm"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	clientfake "k8s.io/client-go/kubernetes/fake"
	ktesting "k8s.io/client-go/testing"
)

func recoveryCluster(t *testing.T) (*SandboxService, *clientfake.Clientset) {
	t.Helper()
	s, _ := sharedService(t)
	return s, attachRecoveryCluster(t, s)
}

func attachRecoveryCluster(t *testing.T, s *SandboxService) *clientfake.Clientset {
	t.Helper()
	cs, d := poolCluster("original")
	s.drv = d
	s.cfg.Pool.Target = d.Target()
	s.cfg.FinalizeTimeout = 20 * time.Minute
	if err := s.cfg.Pool.ValidateStore(t.Context(), s.store); err != nil {
		t.Fatal(err)
	}
	cs.PrependReactor("create", "*", func(a ktesting.Action) (bool, runtime.Object, error) {
		obj := a.(ktesting.CreateAction).GetObject()
		if dep, ok := obj.(*appsv1.Deployment); ok {
			dep.Status.ReadyReplicas = 1
		}
		meta := obj.(metav1.Object)
		meta.SetUID(types.UID("original-" + a.GetResource().Resource))
		meta.SetResourceVersion("4")
		return false, nil, nil
	})
	return cs
}

func ageCancellation(t *testing.T, s *SandboxService, id string, seconds int) {
	t.Helper()
	if r, err := s.store.C.DB.ExecContext(t.Context(), "UPDATE sandboxes SET updated_at=now() - $1 * interval '1 second' WHERE id=$2 AND status='deleting'", seconds, id); err != nil {
		t.Fatal(err)
	} else if n, _ := r.RowsAffected(); n != 1 {
		t.Fatal("missing deletion record")
	}
}

func assertCleanupComplete(t *testing.T, s *SandboxService, id string) {
	t.Helper()
	if _, err := s.Get(id); !errors.Is(err, store.ErrNotFound) {
		t.Error("retained deletion record", err)
	}
	if rows, err := s.drv.List(t.Context()); err != nil || len(rows) != 0 {
		t.Error("left resources after deletion", len(rows), err)
	}
}

func TestCancelInterruptedReplacement(t *testing.T) {
	for _, mode := range []string{"conflict", "secret", "secret-late", "changed-deployment", "changed-secret", "changed-volume"} {
		t.Run(mode, func(t *testing.T) {
			ctx := t.Context()
			s, cs := recoveryCluster(t)
			sb, err := s.Create(ctx, CreateRequest{})
			if err != nil {
				t.Fatal(err)
			}
			id := sb.ID
			waitSvcRunning(t, s, id)
			var late *corev1.Secret
			var injected bool
			cs.ClearActions()
			if mode == "secret" || mode == "secret-late" || mode == "changed-secret" {
				cs.PrependReactor("create", "secrets", func(a ktesting.Action) (bool, runtime.Object, error) {
					injected = true
					late = a.(ktesting.CreateAction).GetObject().(*corev1.Secret).DeepCopy()
					late.UID = "late"
					return true, nil, context.DeadlineExceeded
				})
			} else {
				cs.PrependReactor("delete", "deployments", func(a ktesting.Action) (bool, runtime.Object, error) {
					if injected {
						return false, nil, nil
					}
					injected = true
					return true, nil, apierrors.NewConflict(appsv1.Resource("deployments"), "sbx-"+id, errors.New("changed"))
				})
			}
			if err := s.Reinstall(ctx, id, true); err != nil {
				t.Fatal(err)
			}
			if err := s.Drain(ctx); err != nil || !injected {
				t.Fatal("missed failure", err)
			}
			for _, a := range cs.Actions() {
				if a.Matches("create", "deployments") {
					t.Fatal("advanced past failure")
				}
			}
			peer := New(s.drv, s.store, s.cfg)
			if mode == "changed-deployment" || mode == "changed-secret" || mode == "changed-volume" {
				resource, name := appsv1.SchemeGroupVersion.WithResource("deployments"), "sbx-"+id
				if mode == "changed-secret" {
					resource = corev1.SchemeGroupVersion.WithResource("secrets")
					name += "-env"
				}
				if mode == "changed-volume" {
					resource = corev1.SchemeGroupVersion.WithResource("persistentvolumeclaims")
					name += "-data"
				}
				obj, err := cs.Tracker().Get(resource, "sandboxes", name)
				if err != nil {
					t.Fatal(err)
				}
				obj.(metav1.Object).SetUID("reused-name")
				if err := cs.Tracker().Update(resource, obj, "sandboxes"); err != nil {
					t.Fatal(err)
				}
				if err := peer.Destroy(ctx, id); err == nil {
					t.Error("accepted a reused name")
				}
				if _, err := cs.Tracker().Get(resource, "sandboxes", name); err != nil {
					t.Error("deleted a different object", err)
				}
				return
			}
			cs.ClearActions()
			err = peer.Destroy(ctx, id)
			if mode == "conflict" {
				if err != nil {
					t.Error("original workload stuck", err)
				}
			} else {
				if !errors.Is(err, ErrDeleteAwaitingCreate) {
					t.Fatalf("expected pending secret, got %v", err)
				}
				if rows, err := s.drv.List(ctx); err != nil || len(rows) != 0 {
					t.Fatal("old resources were not removed", err)
				}
				if mode == "secret-late" {
					if err := cs.Tracker().Create(corev1.SchemeGroupVersion.WithResource("secrets"), late, "sandboxes"); err != nil {
						t.Fatal(err)
					}
				} else {
					ageCancellation(t, s, id, 1201)
				}
			}
			for _, a := range cs.Actions() {
				if a.GetVerb() == "delete" {
					p := a.(ktesting.DeleteAction).GetDeleteOptions().Preconditions
					if p == nil || p.UID == nil || string(*p.UID) != "original-"+a.GetResource().Resource || p.ResourceVersion == nil || *p.ResourceVersion != "4" {
						t.Fatal("unfenced cleanup", a.GetResource())
					}
				}
			}
			for range 3 {
				peer.ReconcileOnStartup(ctx)
			}
			if err := peer.Destroy(ctx, id); err != nil {
				t.Error("still stuck", err)
			}
			assertCleanupComplete(t, peer, id)
		})
	}
}

func TestCancellationWindow(t *testing.T) {
	for _, mode := range []string{"cross-deadline", "cross-default-deadline", "temporary-error"} {
		t.Run(mode, func(t *testing.T) {
			ctx := t.Context()
			s, cs := recoveryCluster(t)
			var late *appsv1.Deployment
			cs.PrependReactor("create", "deployments", func(a ktesting.Action) (bool, runtime.Object, error) {
				late = a.(ktesting.CreateAction).GetObject().(*appsv1.Deployment).DeepCopy()
				return true, nil, context.DeadlineExceeded
			})
			sb, err := s.Create(ctx, CreateRequest{})
			if err != nil {
				t.Fatal(err)
			}
			if err := s.Drain(ctx); err != nil || late == nil {
				t.Fatal(err)
			}
			id := sb.ID
			peer := New(s.drv, s.store, s.cfg)
			if mode != "temporary-error" {
				if mode == "cross-deadline" {
					peer.cfg.FinalizeTimeout = time.Second
				} else {
					if err := peer.Destroy(ctx, id); !errors.Is(err, ErrDeleteAwaitingCreate) {
						t.Fatal(err)
					}
					ageCancellation(t, peer, id, 1199)
				}
				committed := false
				cs.PrependReactor("list", "pods", func(a ktesting.Action) (bool, runtime.Object, error) {
					if !committed {
						if err := cs.Tracker().Create(appsv1.SchemeGroupVersion.WithResource("deployments"), late, "sandboxes"); err != nil {
							t.Fatal(err)
						}
						committed = true
						time.Sleep(1100 * time.Millisecond)
					}
					return false, nil, nil
				})
				if err := peer.Destroy(ctx, id); !errors.Is(err, ErrDeleteAwaitingCreate) || !committed {
					t.Error("acknowledged pre-deadline miss", err)
				}
			} else {
				if err := peer.Destroy(ctx, id); !errors.Is(err, ErrDeleteAwaitingCreate) {
					t.Fatal(err)
				}
				ageCancellation(t, peer, id, 1201)
				failed := false
				cs.PrependReactor("get", "deployments", func(ktesting.Action) (bool, runtime.Object, error) {
					if failed {
						return false, nil, nil
					}
					failed = true
					return true, nil, apierrors.NewServiceUnavailable("probe")
				})
				if err := peer.Destroy(ctx, id); !apierrors.IsServiceUnavailable(err) {
					t.Error("lost lookup error", err)
				}
				if err := New(s.drv, s.store, s.cfg).Destroy(ctx, id); err != nil {
					t.Error("observation restarted cancellation", err)
				}
			}
			for range 3 {
				peer.ReconcileOnStartup(ctx)
			}
			assertCleanupComplete(t, peer, id)
		})
	}
}

func TestPartialSecretInventory(t *testing.T) {
	ctx := t.Context()
	s, cs := recoveryCluster(t)
	if err := s.store.Create(ctx, &models.Sandbox{ID: "known", Name: "known", Namespace: "sandboxes", Status: models.StatusCreating}); err != nil {
		t.Fatal(err)
	}
	meta := func(id, suffix string) metav1.ObjectMeta {
		return metav1.ObjectMeta{Name: "sbx-" + id + suffix, Namespace: "sandboxes", Labels: map[string]string{"sandbox-gateway.io/id": id, "app.kubernetes.io/managed-by": "grasp-gateway"}}
	}
	for _, id := range []string{"known", "lost"} {
		_, err := cs.AppsV1().Deployments("sandboxes").Create(ctx, &appsv1.Deployment{ObjectMeta: meta(id, "")}, metav1.CreateOptions{})
		if err != nil {
			t.Fatal(err)
		}
	}
	volumes := cs.CoreV1().PersistentVolumeClaims("sandboxes")
	if _, err := volumes.Create(ctx, &corev1.PersistentVolumeClaim{ObjectMeta: meta("orphan", "-data")}, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	cs.PrependReactor("list", "secrets", func(ktesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewServiceUnavailable("metadata unavailable")
	})
	removed := 0
	for range 3 {
		n, err := s.SweepOrphans(ctx)
		if !apierrors.IsServiceUnavailable(err) {
			t.Error("lost inventory error", err)
		}
		removed += n
	}
	if removed != 2 {
		t.Fatal("missed known candidates", removed)
	}
	if _, err := volumes.Get(ctx, "sbx-orphan-data", metav1.GetOptions{}); !apierrors.IsNotFound(err) {
		t.Fatal("missed orphan volume", err)
	}
	if _, err := cs.AppsV1().Deployments("sandboxes").Get(ctx, "sbx-known", metav1.GetOptions{}); err != nil {
		t.Fatal("lost live workload", err)
	}
}

func TestReinstallStopsAtFailedCheckpoint(t *testing.T) {
	for _, tc := range []struct{ step, verb, resource string }{
		{"removing-original", "delete", "deployments"},
		{"secrets", "create", "secrets"},
		{"persistentvolumeclaims", "create", "persistentvolumeclaims"},
		{"", "create", "deployments"},
	} {
		t.Run(tc.verb+"-"+tc.resource, func(t *testing.T) {
			ctx := t.Context()
			s, _, db := provisioningService(t)
			cs, d := poolCluster("original")
			s.drv = d
			s.cfg.Pool.Target = d.Target()
			if err := s.cfg.Pool.ValidateStore(ctx, s.store); err != nil {
				t.Fatal(err)
			}
			cs.PrependReactor("create", "deployments", func(a ktesting.Action) (bool, runtime.Object, error) {
				a.(ktesting.CreateAction).GetObject().(*appsv1.Deployment).Status.ReadyReplicas = 1
				return false, nil, nil
			})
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
			rejected := false
			if err := db.Callback().Update().Before("gorm:update").Register("test:reject-checkpoint", func(tx *gorm.DB) {
				row, ok := tx.Statement.Dest.(*models.Sandbox)
				if !ok || row.Status != models.StatusCreating {
					return
				}
				spec, err := loadSpec(row)
				if err == nil && spec.Previous != nil && spec.PendingResource == tc.step {
					rejected = true
					tx.AddError(errors.New("checkpoint rejected"))
				}
			}); err != nil {
				t.Fatal(err)
			}
			cs.ClearActions()
			if err := s.Reinstall(ctx, sb.ID, false); err != nil {
				t.Fatal(err)
			}
			if err := s.Drain(ctx); err != nil || !rejected {
				t.Fatal("missed checkpoint", err)
			}
			for _, a := range cs.Actions() {
				if a.Matches(tc.verb, tc.resource) {
					t.Fatal("write dispatched without checkpoint")
				}
			}
			row, err := s.Get(sb.ID)
			if err != nil {
				t.Fatal(err)
			}
			if tc.verb == "delete" {
				if row.Status != models.StatusRunning || row.EnvJSON != before.EnvJSON || pendingReinstall(row) {
					t.Error("lost unsent binding")
				}
			} else if row.Status != models.StatusError || !pendingReinstall(row) {
				t.Error("lost interrupted replacement")
			}
			peer := New(d, s.store, s.cfg)
			peer.cfg.FinalizeTimeout = time.Nanosecond
			if err := peer.Destroy(ctx, sb.ID); err != nil {
				t.Fatal(err)
			}
			assertCleanupComplete(t, peer, sb.ID)
		})
	}
}
