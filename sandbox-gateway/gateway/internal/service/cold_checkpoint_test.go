package service

import (
	"context"
	"errors"
	"runtime"
	"testing"

	"sandbox-gateway/internal/driver"
	kube "sandbox-gateway/internal/driver/kubernetes"
	"sandbox-gateway/internal/models"
	"sandbox-gateway/internal/store"

	"gorm.io/gorm"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	k8sruntime "k8s.io/apimachinery/pkg/runtime"
	clientfake "k8s.io/client-go/kubernetes/fake"
	ktesting "k8s.io/client-go/testing"
)

func recoveryReplica(t *testing.T, s *SandboxService, cs *clientfake.Clientset, st *store.Store) *SandboxService {
	t.Helper()
	d := kube.NewFromClient(cs, kube.Options{Namespace: "sandboxes"})
	cfg := s.cfg
	cfg.Pool.Target = d.Target()
	if err := cfg.Pool.ValidateStore(t.Context(), st); err != nil {
		t.Fatal(err)
	}
	return New(d, st, cfg)
}

// Seed a committed prerequisite whose response was lost. The next restore
// must update this Secret conditionally instead of issuing another POST.
func seedRestoreSecret(t *testing.T, s *SandboxService, cs *clientfake.Clientset, id string) *SandboxService {
	t.Helper()
	ctx := t.Context()
	once := true
	cs.PrependReactor("create", "secrets", func(a ktesting.Action) (bool, k8sruntime.Object, error) {
		if !once {
			return false, nil, nil
		}
		once = false
		secret := a.(ktesting.CreateAction).GetObject().(*corev1.Secret).DeepCopy()
		secret.UID, secret.ResourceVersion = "kept-secret", "17"
		if err := cs.Tracker().Create(a.GetResource(), secret, a.GetNamespace()); err != nil {
			return true, nil, err
		}
		return true, nil, context.DeadlineExceeded
	})
	if err := s.StartPrepared(ctx, id, driver.StartOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := s.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	peer := New(s.drv, s.store, s.cfg)
	if row, err := peer.Poll(ctx, id); err != nil || row.Status != models.StatusError {
		t.Fatal("missing committed prerequisite", err)
	}
	return peer
}

func TestColdRestoreCrashAfterWrite(t *testing.T) {
	for _, tc := range []struct{ verb, resource, pending, uid string }{
		{"create", "secrets", "secrets", ""},
		{"update", "secrets", "secrets", "kept-secret"},
		{"create", "persistentvolumeclaims", "persistentvolumeclaims", ""},
		{"create", "deployments", "", ""},
	} {
		t.Run(tc.verb+"-"+tc.resource, func(t *testing.T) {
			ctx := t.Context()
			s, cs, id := archivedCluster(t)
			if tc.verb == "update" {
				s = seedRestoreSecret(t, s, cs, id)
			}
			var saved driver.Spec
			var opID string
			var writeErr error
			interrupted := false
			cs.ClearActions()
			cs.PrependReactor(tc.verb, tc.resource, func(a ktesting.Action) (bool, k8sruntime.Object, error) {
				if interrupted {
					return false, nil, nil
				}
				interrupted = true
				row, err := s.Get(id)
				if err != nil {
					writeErr = err
					runtime.Goexit()
				}
				saved, writeErr = loadSpec(row)
				if writeErr != nil {
					runtime.Goexit()
				}
				if tc.verb == "update" {
					obj := a.(ktesting.UpdateAction).GetObject().(*corev1.Secret).DeepCopy()
					opID = obj.Annotations["sandbox-gateway.io/create"]
					obj.ResourceVersion = "18"
					writeErr = cs.Tracker().Update(a.GetResource(), obj, a.GetNamespace())
				} else {
					obj := a.(ktesting.CreateAction).GetObject().DeepCopyObject()
					meta := obj.(metav1.Object)
					meta.SetUID("committed")
					meta.SetResourceVersion("43")
					opID = meta.GetAnnotations()["sandbox-gateway.io/create"]
					if dep, ok := obj.(*appsv1.Deployment); ok {
						opID = dep.Spec.Template.Annotations["sandbox-gateway.io/create"]
						dep.Status.ReadyReplicas = 1
					}
					writeErr = cs.Tracker().Create(a.GetResource(), obj, a.GetNamespace())
				}
				// End the worker without returning to allocationFailed or recoverCreate.
				runtime.Goexit()
				return true, nil, nil
			})
			if err := s.StartPrepared(ctx, id, driver.StartOptions{}); err != nil {
				t.Fatal(err)
			}
			if err := s.Drain(ctx); err != nil || writeErr != nil || !interrupted {
				t.Fatal("write not committed", err, writeErr)
			}
			if opID == "" || saved.CreateID != opID || saved.PendingResource != tc.pending || saved.PendingUID != tc.uid {
				t.Errorf("wrong durable intent for %s: resource=%q uid=%q idMatches=%t", tc.resource, saved.PendingResource, saved.PendingUID, saved.CreateID == opID)
			}
			peer := recoveryReplica(t, s, cs, replicaStore(t))
			peer.ReconcileOnStartup(ctx)
			row, err := peer.Get(id)
			if err != nil {
				t.Fatal(err)
			}
			if tc.resource != "deployments" {
				if row.Status != models.StatusError || !row.WorkloadReleased {
					t.Error("did not expose interrupted prerequisite", row.Status)
				}
				if err := peer.StartPrepared(ctx, id, driver.StartOptions{RuntimeURL: "https://runtime.invalid/fresh"}); err != nil {
					t.Fatal(err)
				}
				if err := peer.Drain(ctx); err != nil {
					t.Fatal(err)
				}
				row, err = peer.Get(id)
				if err != nil {
					t.Fatal(err)
				}
				if env, err := row.Env(); err != nil || env["GRASP_RUNTIME_URL"] != "https://runtime.invalid/fresh" {
					t.Error("lost fresh inputs")
				}
			}
			requests := 0
			for _, a := range cs.Actions() {
				if a.Matches("create", "deployments") {
					requests++
				}
			}
			if row.Status != models.StatusRunning || row.WorkloadReleased || requests != 1 {
				t.Fatalf("status=%v workload requests=%d", row.Status, requests)
			}
			if err := peer.Destroy(ctx, id); err != nil {
				t.Fatal("confirmed attempt still pending", err)
			}
			assertCleanupComplete(t, peer, id)
		})
	}
}

func TestStaleColdCheckpointFailure(t *testing.T) {
	ctx := t.Context()
	s, _, id := archivedCluster(t)
	previous, err := s.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	next := *previous
	spec, err := loadSpec(&next)
	if err != nil {
		t.Fatal(err)
	}
	spec.CreateID, spec.PendingResource = "new-operation", "secrets"
	next.Status = models.StatusCreating
	if err := saveSpec(&next, spec); err != nil {
		t.Fatal(err)
	}
	if err := s.store.Save(ctx, &next); err != nil {
		t.Fatal(err)
	}
	// Compare database versions at PostgreSQL timestamp precision.
	committed, err := s.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	s.failCreateCheckpoint(ctx, previous, "stale-operation")
	row, err := s.Get(id)
	if err != nil || row.Status != models.StatusCreating || !row.UpdatedAt.Equal(committed.UpdatedAt) {
		t.Fatal("old failure settled a newer restore", err)
	}
}

// A failed database write must stop the provider request, even when the
// commit succeeded and only the acknowledgement was lost.
func TestColdRestoreCheckpointFailure(t *testing.T) {
	for _, tc := range []struct{ verb, resource, pending string }{
		{"create", "secrets", "secrets"},
		{"update", "secrets", "secrets"},
		{"create", "persistentvolumeclaims", "persistentvolumeclaims"},
		{"create", "deployments", ""},
	} {
		for _, failure := range []string{"rejected", "lost-ack"} {
			t.Run(tc.verb+"-"+tc.resource+"/"+failure, func(t *testing.T) {
				ctx := t.Context()
				s, _, db := provisioningService(t)
				cs, d := poolCluster("original")
				s.drv = d
				s.cfg.Pool.Target = d.Target()
				if err := s.cfg.Pool.ValidateStore(ctx, s.store); err != nil {
					t.Fatal(err)
				}
				cs.PrependReactor("create", "deployments", func(a ktesting.Action) (bool, k8sruntime.Object, error) {
					a.(ktesting.CreateAction).GetObject().(*appsv1.Deployment).Status.ReadyReplicas = 1
					return false, nil, nil
				})
				sb, err := s.Create(ctx, CreateRequest{})
				if err != nil {
					t.Fatal(err)
				}
				waitSvcRunning(t, s, sb.ID)
				ticket, active, err := s.PrepareFileStop(ctx, sb.ID)
				if err != nil || !active {
					t.Fatal(err)
				}
				if err := s.ConfirmFileStop(ctx, sb.ID, 1, ticket); err != nil {
					t.Fatal(err)
				}
				if tc.verb == "update" {
					s = seedRestoreSecret(t, s, cs, sb.ID)
				}
				injected := false
				reject := func(tx *gorm.DB) {
					row, ok := tx.Statement.Dest.(*models.Sandbox)
					if !ok || injected || row.Status != models.StatusCreating || !row.WorkloadReleased {
						return
					}
					spec, err := loadSpec(row)
					if err != nil || spec.CreateID == "" || spec.PendingResource != tc.pending || (spec.PendingUID != "") != (tc.verb == "update") {
						return
					}
					injected = true
					tx.AddError(errors.New("checkpoint failed"))
				}
				if failure == "lost-ack" {
					err = db.Callback().Update().After("gorm:commit_or_rollback_transaction").Register("test:lost-cold-ack", reject)
				} else {
					err = db.Callback().Update().Before("gorm:update").Register("test:reject-cold-write", reject)
				}
				if err != nil {
					t.Fatal(err)
				}
				cs.ClearActions()
				if err := s.StartPrepared(ctx, sb.ID, driver.StartOptions{}); err != nil {
					t.Fatal(err)
				}
				if err := s.Drain(ctx); err != nil || !injected {
					t.Fatal("missed checkpoint", err)
				}
				for _, a := range cs.Actions() {
					if a.Matches(tc.verb, tc.resource) || a.Matches("create", "deployments") {
						t.Fatal("dispatched without confirmation", a.GetResource())
					}
				}
				row, err := s.Get(sb.ID)
				if err != nil || !row.WorkloadReleased || row.Status != models.StatusError {
					t.Fatal("failed checkpoint not retryable", err)
				}
				peer := New(s.drv, s.store, s.cfg)
				if err := peer.StartPrepared(ctx, sb.ID, driver.StartOptions{}); err != nil {
					t.Fatal(err)
				}
				if err := peer.Drain(ctx); err != nil {
					t.Fatal(err)
				}
				row, err = peer.Get(sb.ID)
				if err != nil || row.WorkloadReleased || row.Status != models.StatusRunning {
					t.Fatal("retry did not finish", err)
				}
				if err := peer.Destroy(ctx, sb.ID); err != nil {
					t.Fatal("waited for a request never sent", err)
				}
				assertCleanupComplete(t, peer, sb.ID)
			})
		}
	}
}
