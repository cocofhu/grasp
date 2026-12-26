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
	"k8s.io/apimachinery/pkg/types"
	clientfake "k8s.io/client-go/kubernetes/fake"
	ktesting "k8s.io/client-go/testing"
)

// Both requests leave the API server without a response. Either one can
// still win the name when cancellation starts, including a prerequisite.
func TestColdRestoreTracksBothWrites(t *testing.T) {
	for _, resource := range []string{"deployments", "secrets", "persistentvolumeclaims"} {
		for _, first := range []int{0, 1} {
			t.Run(resource+"/"+[]string{"old-first", "new-first"}[first], func(t *testing.T) {
				ctx := t.Context()
				s, cs, id := archivedCluster(t)
				d := kube.NewFromClient(cs, kube.Options{Namespace: "sandboxes"})
				cfg := s.cfg
				cfg.Pool.Target = d.Target()
				st := replicaStore(t)
				if err := cfg.Pool.ValidateStore(ctx, st); err != nil {
					t.Fatal(err)
				}
				replica := New(d, st, cfg)
				var pending []runtime.Object
				var gvr schema.GroupVersionResource
				cs.PrependReactor("create", resource, func(a ktesting.Action) (bool, runtime.Object, error) {
					gvr = a.GetResource()
					obj := a.(ktesting.CreateAction).GetObject().DeepCopyObject()
					meta := obj.(metav1.Object)
					meta.SetUID(types.UID([]string{"old-write", "new-write"}[len(pending)]))
					meta.SetResourceVersion("32")
					pending = append(pending, obj)
					return true, nil, context.DeadlineExceeded
				})
				for i, peer := range []*SandboxService{s, replica} {
					if err := peer.StartPrepared(ctx, id, driver.StartOptions{}); err != nil {
						t.Fatal(err)
					}
					if err := peer.Drain(ctx); err != nil || len(pending) != i+1 {
						t.Fatal("restore was not dispatched", len(pending), err)
					}
					if i == 0 {
						probe := New(s.drv, s.store, s.cfg)
						probe.cfg.FinalizeTimeout = time.Nanosecond
						if row, err := probe.Poll(ctx, id); err != nil || row.Status != models.StatusError {
							t.Fatal("first attempt did not expire", err)
						}
					}
				}
				commit := func(i int) {
					t.Helper()
					if err := cs.Tracker().Create(gvr, pending[i], "sandboxes"); err != nil {
						t.Fatal(err)
					}
				}
				commit(first)
				peer := New(s.drv, s.store, s.cfg)
				if err := peer.Destroy(ctx, id); !errors.Is(err, ErrDeleteAwaitingCreate) {
					t.Fatal("first delete must wait for other write", err)
				}
				if row, err := s.Get(id); err != nil || row.Status != models.StatusDeleting {
					t.Fatal("lost deletion intent", err)
				}
				if rows, err := s.drv.List(ctx); err != nil || len(rows) != 0 {
					t.Fatal("committed resource survived", len(rows), err)
				}
				commit(1 - first)
				New(d, st, cfg).ReconcileOnStartup(ctx)
				assertCleanupComplete(t, s, id)
			})
		}
	}
}

func TestSettledReinstallDoesNotDelayDelete(t *testing.T) {
	for _, tc := range []struct {
		name, verb, resource string
		timeout              bool
	}{
		{"deployment-denied", "create", "deployments", false},
		{"secret-denied", "update", "secrets", false},
		{"volume-denied", "create", "persistentvolumeclaims", false},
		{"secret-superseded", "update", "secrets", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			s, cs := recoveryCluster(t)
			sb, err := s.Create(ctx, CreateRequest{})
			if err != nil {
				t.Fatal(err)
			}
			id := sb.ID
			waitSvcRunning(t, s, id)
			var target types.UID
			calls := 0
			cs.PrependReactor(tc.verb, tc.resource, func(a ktesting.Action) (bool, runtime.Object, error) {
				calls++
				if tc.verb == "update" {
					current := a.(ktesting.UpdateAction).GetObject().(*corev1.Secret)
					if calls == 1 {
						target = current.UID
					}
					if target == "" || current.UID != target || current.ResourceVersion == "" {
						return true, nil, errors.New("lost secret preconditions")
					}
					if calls > 1 {
						current.ResourceVersion = "7"
					}
				}
				if calls != 1 {
					return false, nil, nil
				}
				if tc.timeout {
					return true, nil, context.DeadlineExceeded
				}
				return true, nil, apierrors.NewBadRequest("rejected by admission")
			})
			if err := s.Reinstall(ctx, id, tc.resource != "persistentvolumeclaims"); err != nil {
				t.Fatal(err)
			}
			if err := s.Drain(ctx); err != nil || calls != 1 {
				t.Fatal("missing injection", err)
			}
			if row, err := s.Get(id); err != nil || row.Status != models.StatusError {
				t.Fatal("unexpected first rollout", err)
			}
			peer := New(s.drv, s.store, s.cfg)
			if err := peer.Reinstall(ctx, id, true); err != nil {
				t.Fatal(err)
			}
			if err := peer.Drain(ctx); err != nil || calls != 2 {
				t.Fatal("missing replacement", err, calls)
			}
			if row, err := s.Get(id); err != nil || row.Status != models.StatusRunning {
				t.Fatal("replacement failed", err)
			}
			if err := New(s.drv, s.store, s.cfg).Destroy(ctx, id); err != nil {
				t.Fatal("waited on a settled write", err)
			}
			assertCleanupComplete(t, s, id)
		})
	}
}

func archivedReplacement(t *testing.T, resource string) (*SandboxService, *clientfake.Clientset, string, func() error) {
	t.Helper()
	ctx := t.Context()
	s, cs, id, commit := delayedReplacement(t, resource)
	peer := New(s.drv, s.store, s.cfg)
	if err := peer.Reinstall(ctx, id, resource != "persistentvolumeclaims"); err != nil {
		t.Fatal(err)
	}
	waitSvcRunning(t, peer, id)
	ticket, active, err := peer.PrepareFileStop(ctx, id)
	if err != nil || !active {
		t.Fatal(err)
	}
	if err := peer.ConfirmFileStop(ctx, id, 1, ticket); err != nil {
		t.Fatal(err)
	}
	if rows, err := s.drv.List(ctx); err != nil || len(rows) != 0 {
		t.Fatal("archive did not stop workload", err)
	}
	return peer, cs, id, commit
}

func TestArchivedReplacementCleanup(t *testing.T) {
	for _, resource := range []string{"deployments", "persistentvolumeclaims", "secrets"} {
		t.Run(resource, func(t *testing.T) {
			ctx := t.Context()
			peer, cs, id, commit := archivedReplacement(t, resource)
			s := New(peer.drv, peer.store, peer.cfg)
			if err := commit(); err != nil {
				t.Fatal(err)
			}
			cs.ClearActions()
			for range 3 {
				New(s.drv, s.store, s.cfg).ReconcileOnStartup(ctx)
			}
			if rows, err := s.drv.List(ctx); err != nil || len(rows) != 0 {
				t.Fatal("left a late object after archive", len(rows), err)
			}
			removed := 0
			for _, a := range cs.Actions() {
				if a.Matches("delete", resource) {
					removed++
					p := a.(ktesting.DeleteAction).GetDeleteOptions().Preconditions
					if p == nil || p.UID == nil || *p.UID != "delayed-first" || p.ResourceVersion == nil || *p.ResourceVersion != "17" {
						t.Fatal("unconditional delete")
					}
				}
			}
			if removed != 1 {
				t.Fatal("unexpected delete count", removed)
			}
			row, err := s.Get(id)
			if err != nil || row.Status != models.StatusStopped || !row.WorkloadReleased {
				t.Fatal("lost archive", err)
			}
			if err := peer.StartPrepared(ctx, id, driver.StartOptions{}); err != nil {
				t.Fatal(err)
			}
			waitSvcRunning(t, peer, id)
			New(s.drv, s.store, s.cfg).ReconcileOnStartup(ctx)
			if _, err := cs.AppsV1().Deployments("sandboxes").Get(ctx, "sbx-"+id, metav1.GetOptions{}); err != nil {
				t.Fatal("removed active restore", err)
			}
			if err := peer.Destroy(ctx, id); err != nil {
				t.Fatal("waited for archived write twice", err)
			}
		})
	}
}

func TestArchiveCleanupGuards(t *testing.T) {
	for _, mode := range []string{"unknown", "read-failed", "delete-failed", "write-failed", "before-start", "explicit-delete"} {
		t.Run(mode, func(t *testing.T) {
			ctx := t.Context()
			s, cs, id, commit := archivedReplacement(t, "deployments")
			peer := New(s.drv, s.store, s.cfg)
			if err := commit(); err != nil {
				t.Fatal(err)
			}
			deps := cs.AppsV1().Deployments("sandboxes")
			name := "sbx-" + id
			switch mode {
			case "before-start":
				if err := peer.StartPrepared(ctx, id, driver.StartOptions{}); err != nil {
					t.Fatal(err)
				}
				waitSvcRunning(t, peer, id)
				s.ReconcileOnStartup(ctx)
				if dep, err := deps.Get(ctx, name, metav1.GetOptions{}); err != nil || dep.UID == "delayed-first" {
					t.Fatal("lost active workload", err)
				}
			case "explicit-delete":
				if err := peer.Destroy(ctx, id); err != nil {
					t.Fatal("failed to remove released archive", err)
				}
				assertCleanupComplete(t, s, id)
				return
			default:
				if mode == "unknown" {
					dep, err := deps.Get(ctx, name, metav1.GetOptions{})
					if err != nil {
						t.Fatal(err)
					}
					dep.Spec.Template.Annotations["sandbox-gateway.io/reinstall"] = "foreign"
					if _, err := deps.Update(ctx, dep, metav1.UpdateOptions{}); err != nil {
						t.Fatal(err)
					}
				} else if mode == "write-failed" {
					if _, err := s.store.C.DB.ExecContext(ctx, "ALTER TABLE sandboxes ADD CONSTRAINT retry_progress CHECK(status <> 'stopped') NOT VALID"); err != nil {
						t.Fatal(err)
					}
				} else {
					fail := true
					verb := "get"
					if mode == "delete-failed" {
						verb = "delete"
					}
					cs.PrependReactor(verb, "deployments", func(ktesting.Action) (bool, runtime.Object, error) {
						if !fail {
							return false, nil, nil
						}
						fail = false
						return true, nil, apierrors.NewServiceUnavailable("transient error")
					})
				}
				cs.ClearActions()
				peer.ReconcileOnStartup(ctx)
				if _, err := deps.Get(ctx, name, metav1.GetOptions{}); err != nil {
					t.Fatal("lost unconfirmed object", err)
				}
				if mode == "unknown" {
					for _, a := range cs.Actions() {
						if a.GetVerb() != "get" {
							t.Fatal("modified unknown workload", a.GetVerb())
						}
					}
					return
				}
				if mode == "write-failed" {
					if _, err := s.store.C.DB.ExecContext(ctx, "ALTER TABLE sandboxes DROP CONSTRAINT retry_progress"); err != nil {
						t.Fatal(err)
					}
				}
				s.ReconcileOnStartup(ctx)
				if _, err := deps.Get(ctx, name, metav1.GetOptions{}); !apierrors.IsNotFound(err) {
					t.Fatal("retry did not reclaim delayed deployment", err)
				}
			}
			if err := peer.Destroy(ctx, id); err != nil {
				t.Fatal("unexpected pending write", err)
			}
			assertCleanupComplete(t, s, id)
		})
	}
}

func TestConditionalUpdateCannotRecreateSecret(t *testing.T) {
	for _, mode := range []string{"gone", "both-time-out", "later-rejected", "later-deployment-timeout"} {
		t.Run(mode, func(t *testing.T) {
			ctx := t.Context()
			s, cs := recoveryCluster(t)
			sb, err := s.Create(ctx, CreateRequest{})
			if err != nil {
				t.Fatal(err)
			}
			waitSvcRunning(t, s, sb.ID)
			calls := 0
			cs.PrependReactor("update", "secrets", func(a ktesting.Action) (bool, runtime.Object, error) {
				calls++
				if calls == 1 || mode == "both-time-out" {
					return true, nil, context.DeadlineExceeded
				}
				if mode == "later-rejected" {
					return true, nil, apierrors.NewBadRequest("invalid")
				}
				return false, nil, nil
			})
			if err := s.Reinstall(ctx, sb.ID, true); err != nil {
				t.Fatal(err)
			}
			if err := s.Drain(ctx); err != nil || calls != 1 {
				t.Fatal("missed update", err)
			}
			var late *appsv1.Deployment
			if mode == "gone" {
				if err := cs.CoreV1().Secrets("sandboxes").Delete(ctx, "sbx-"+sb.ID+"-env", metav1.DeleteOptions{}); err != nil {
					t.Fatal(err)
				}
			} else {
				if mode == "later-deployment-timeout" {
					cs.PrependReactor("create", "deployments", func(a ktesting.Action) (bool, runtime.Object, error) {
						late = a.(ktesting.CreateAction).GetObject().(*appsv1.Deployment).DeepCopy()
						return true, nil, context.DeadlineExceeded
					})
				}
				peer := New(s.drv, s.store, s.cfg)
				if err := peer.Reinstall(ctx, sb.ID, true); err != nil {
					t.Fatal(err)
				}
				if err := peer.Drain(ctx); err != nil || calls != 2 {
					t.Fatal("missed second update", err)
				}
			}
			owner := New(s.drv, s.store, s.cfg)
			err = owner.Destroy(ctx, sb.ID)
			if mode == "later-deployment-timeout" {
				if !errors.Is(err, ErrDeleteAwaitingCreate) || late == nil {
					t.Fatal("lost unconfirmed POST", err)
				}
				if err := cs.Tracker().Create(appsv1.SchemeGroupVersion.WithResource("deployments"), late, "sandboxes"); err != nil {
					t.Fatal(err)
				}
				owner.ReconcileOnStartup(ctx)
			} else if err != nil {
				t.Fatal("deleted UID cannot be updated", err)
			}
			assertCleanupComplete(t, s, sb.ID)
		})
	}
}

// The first GET made by the start handler sees a ready, matching workload.
// A failed confirmation must leave the original operation retryable.
func TestColdAdoptionRequiresDurableConfirmation(t *testing.T) {
	ctx := t.Context()
	s, cs, id := archivedCluster(t)
	var late *appsv1.Deployment
	cs.PrependReactor("create", "deployments", func(a ktesting.Action) (bool, runtime.Object, error) {
		late = a.(ktesting.CreateAction).GetObject().(*appsv1.Deployment).DeepCopy()
		late.Status.ReadyReplicas = 1
		return true, nil, context.DeadlineExceeded
	})
	if err := s.StartPrepared(ctx, id, driver.StartOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := s.Drain(ctx); err != nil || late == nil {
		t.Fatal("restore not dispatched", err)
	}
	peer := New(s.drv, s.store, s.cfg)
	peer.cfg.FinalizeTimeout = time.Nanosecond
	before, err := peer.Poll(ctx, id)
	if err != nil || before.Status != models.StatusError {
		t.Fatal("restore did not expire", err)
	}
	if err := cs.Tracker().Create(appsv1.SchemeGroupVersion.WithResource("deployments"), late, "sandboxes"); err != nil {
		t.Fatal(err)
	}
	cs.ClearActions()
	db := s.store.C.DB
	if _, err := db.ExecContext(ctx, "ALTER TABLE sandboxes ADD CONSTRAINT reject_confirmation CHECK(status <> 'running') NOT VALID"); err != nil {
		t.Fatal(err)
	}
	fresh := driver.StartOptions{RuntimeURL: "https://runtime.invalid/fresh"}
	if err := peer.StartPrepared(ctx, id, fresh); err == nil {
		t.Fatal("confirmed without a durable binding")
	}
	if row, err := s.Get(id); err != nil || row.Status != models.StatusError || row.SpecJSON != before.SpecJSON || row.EnvJSON != before.EnvJSON {
		t.Fatal("lost previous intent", err)
	}
	if _, err := db.ExecContext(ctx, "ALTER TABLE sandboxes DROP CONSTRAINT reject_confirmation"); err != nil {
		t.Fatal(err)
	}
	retry, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if err := New(s.drv, s.store, s.cfg).StartPrepared(retry, id, fresh); err != nil {
		t.Fatal(err)
	}
	if row, err := s.Get(id); err != nil || row.Status != models.StatusRunning || row.WorkloadReleased || row.EnvJSON != before.EnvJSON {
		t.Fatal("failed to adopt on retry", err)
	}
	for _, a := range cs.Actions() {
		if a.GetVerb() != "get" {
			t.Fatal("modified deployment during adoption", a.GetVerb())
		}
	}
}
