package service

import (
	"context"
	"errors"
	goruntime "runtime"
	"strings"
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
	for _, mode := range []string{"conflict", "secret", "secret-late", "update", "update-interrupted", "update-lost-reply", "changed-deployment", "changed-secret", "changed-volume"} {
		t.Run(mode, func(t *testing.T) {
			ctx := t.Context()
			s, cs := recoveryCluster(t)
			sb, err := s.Create(ctx, CreateRequest{})
			if err != nil {
				t.Fatal(err)
			}
			id := sb.ID
			waitSvcRunning(t, s, id)
			late, update := interruptReplacement(t, s, cs, id, mode)
			peer := recoveryReplica(t, s, cs, replicaStore(t))
			if update != nil {
				checkInterruptedUpdate(t, peer, id, update)
			}
			if strings.HasPrefix(mode, "changed-") {
				checkReusedName(t, peer, cs, id, mode)
				return
			}
			cs.ClearActions()
			cancelReplacement(t, peer, cs, id, mode, late)
			checkReplacementDeletes(t, cs, mode)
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

func cancelReplacement(t *testing.T, peer *SandboxService, cs *clientfake.Clientset, id, mode string, late *corev1.Secret) {
	t.Helper()
	err := peer.Destroy(t.Context(), id)
	if late == nil {
		if err != nil {
			t.Fatal("original workload stuck", err)
		}
		return
	}
	if !errors.Is(err, ErrDeleteAwaitingCreate) {
		t.Fatalf("expected pending secret, got %v", err)
	}
	if rows, err := peer.drv.List(t.Context()); err != nil || len(rows) != 0 {
		t.Fatal("old resources were not removed", err)
	}
	if mode == "secret-late" {
		if err := cs.Tracker().Create(corev1.SchemeGroupVersion.WithResource("secrets"), late, "sandboxes"); err != nil {
			t.Fatal(err)
		}
	} else {
		ageCancellation(t, peer, id, 1201)
	}
}

func removeOriginalSecret(t *testing.T, cs *clientfake.Clientset, id string) {
	t.Helper()
	if err := cs.CoreV1().Secrets("sandboxes").Delete(t.Context(), "sbx-"+id+"-env", metav1.DeleteOptions{}); err != nil {
		t.Fatal(err)
	}
}

func interruptReplacement(t *testing.T, s *SandboxService, cs *clientfake.Clientset, id, mode string) (*corev1.Secret, *corev1.Secret) {
	t.Helper()
	ctx := t.Context()
	var late, update *corev1.Secret
	var conflict bool
	switch mode {
	case "secret", "secret-late":
		removeOriginalSecret(t, cs, id)
		cs.PrependReactor("create", "secrets", func(a ktesting.Action) (bool, runtime.Object, error) {
			late = a.(ktesting.CreateAction).GetObject().(*corev1.Secret).DeepCopy()
			late.UID = "late"
			return true, nil, context.DeadlineExceeded
		})
	case "update", "update-interrupted", "update-lost-reply", "changed-secret":
		cs.PrependReactor("update", "secrets", func(a ktesting.Action) (bool, runtime.Object, error) {
			update = a.(ktesting.UpdateAction).GetObject().(*corev1.Secret).DeepCopy()
			if mode == "update-lost-reply" {
				committed := update.DeepCopy()
				committed.ResourceVersion = "5"
				if err := cs.Tracker().Update(a.GetResource(), committed, a.GetNamespace()); err != nil {
					t.Error(err)
				}
			}
			if mode == "update-interrupted" || mode == "update-lost-reply" {
				// The next owner can only use the pre-write checkpoint.
				goruntime.Goexit()
			}
			return true, nil, context.DeadlineExceeded
		})
	default:
		cs.PrependReactor("delete", "deployments", func(a ktesting.Action) (bool, runtime.Object, error) {
			if conflict {
				return false, nil, nil
			}
			conflict = true
			return true, nil, apierrors.NewConflict(appsv1.Resource("deployments"), "sbx-"+id, errors.New("changed"))
		})
	}
	cs.ClearActions()
	if err := s.Reinstall(ctx, id, true); err != nil {
		t.Fatal(err)
	}
	if err := s.Drain(ctx); err != nil || (!conflict && late == nil && update == nil) {
		t.Fatal("missed failure", err)
	}
	for _, a := range cs.Actions() {
		if a.Matches("create", "deployments") || (update != nil && a.Matches("create", "secrets")) {
			t.Fatal("unexpected write", a.GetResource())
		}
	}
	return late, update
}

func checkInterruptedUpdate(t *testing.T, s *SandboxService, id string, update *corev1.Secret) {
	t.Helper()
	row, err := s.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	spec, err := loadSpec(row)
	if err != nil || spec.PendingResource != "secrets" || spec.PendingUID != "original-secrets" ||
		spec.ReinstallID == "" || spec.ReinstallID != update.Annotations["sandbox-gateway.io/reinstall"] ||
		string(update.UID) != spec.PendingUID || update.ResourceVersion != "4" {
		t.Fatal("missing conditional update checkpoint", err)
	}
}

func checkReusedName(t *testing.T, peer *SandboxService, cs *clientfake.Clientset, id, mode string) {
	t.Helper()
	resource, name := appsv1.SchemeGroupVersion.WithResource("deployments"), "sbx-"+id
	switch mode {
	case "changed-secret":
		resource = corev1.SchemeGroupVersion.WithResource("secrets")
		name += "-env"
	case "changed-volume":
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
	if err := peer.Destroy(t.Context(), id); err == nil {
		t.Error("accepted a reused name")
	}
	if _, err := cs.Tracker().Get(resource, "sandboxes", name); err != nil {
		t.Error("deleted a different object", err)
	}
}

func checkReplacementDeletes(t *testing.T, cs *clientfake.Clientset, mode string) {
	t.Helper()
	for _, a := range cs.Actions() {
		if a.GetVerb() != "delete" {
			continue
		}
		version := "4"
		if mode == "update-lost-reply" && a.Matches("delete", "secrets") {
			version = "5"
		}
		p := a.(ktesting.DeleteAction).GetDeleteOptions().Preconditions
		if p == nil || p.UID == nil || string(*p.UID) != "original-"+a.GetResource().Resource || p.ResourceVersion == nil || *p.ResourceVersion != version {
			t.Fatal("unfenced cleanup", a.GetResource())
		}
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
	for _, tc := range []struct{ step, verb, resource, uid string }{
		{"removing-original", "delete", "deployments", ""},
		{"secrets", "create", "secrets", ""},
		{"secrets", "update", "secrets", "original-secrets"},
		{"persistentvolumeclaims", "create", "persistentvolumeclaims", ""},
		{"", "create", "deployments", ""},
	} {
		t.Run(tc.verb+"-"+tc.resource, func(t *testing.T) {
			ctx := t.Context()
			s, _, db := provisioningService(t)
			cs := attachRecoveryCluster(t, s)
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
			if tc.verb == "create" && tc.resource == "secrets" {
				removeOriginalSecret(t, cs, sb.ID)
			}
			cs.ClearActions()
			rejected := rejectReplacementCheckpoint(t, db, cs, tc.step, tc.uid)
			if err := s.Reinstall(ctx, sb.ID, false); err != nil {
				t.Fatal(err)
			}
			if err := s.Drain(ctx); err != nil || *rejected < 0 {
				t.Fatal("missed checkpoint", err)
			}
			for i, a := range cs.Actions() {
				if a.Matches(tc.verb, tc.resource) || (i >= *rejected && a.GetVerb() != "get") {
					t.Fatal("write dispatched without checkpoint", a.GetVerb(), a.GetResource())
				}
			}
			checkRejectedReplacement(t, s, before, tc.step)
		})
	}
}

func rejectReplacementCheckpoint(t *testing.T, db *gorm.DB, cs *clientfake.Clientset, step, uid string) *int {
	t.Helper()
	rejected := -1
	if err := db.Callback().Update().Before("gorm:update").Register("test:reject-checkpoint", func(tx *gorm.DB) {
		row, ok := tx.Statement.Dest.(*models.Sandbox)
		if !ok || row.Status != models.StatusCreating {
			return
		}
		spec, err := loadSpec(row)
		if err == nil && spec.Previous != nil && spec.PendingResource == step && spec.PendingUID == uid && spec.ReinstallID != "" {
			rejected = len(cs.Actions())
			_ = tx.AddError(errors.New("checkpoint rejected"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	return &rejected
}

func checkRejectedReplacement(t *testing.T, s *SandboxService, before *models.Sandbox, step string) {
	t.Helper()
	row, err := s.Get(before.ID)
	if err != nil {
		t.Fatal(err)
	}
	if step == "removing-original" {
		if row.Status != models.StatusRunning || row.EnvJSON != before.EnvJSON || pendingReinstall(row) {
			t.Error("lost unsent binding")
		}
	} else {
		spec, err := loadSpec(row)
		if err != nil || row.Status != models.StatusError || !pendingReinstall(row) || spec.Previous == nil ||
			spec.Previous.Completed != nil || spec.PendingResource == step {
			t.Error("lost interrupted replacement", err)
		}
	}
	peer := New(s.drv, s.store, s.cfg)
	if err := peer.Destroy(t.Context(), before.ID); err != nil {
		t.Fatal(err)
	}
	assertCleanupComplete(t, peer, before.ID)
}
