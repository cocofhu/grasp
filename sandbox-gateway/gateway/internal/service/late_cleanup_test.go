package service

import (
	"errors"
	"testing"
	"time"

	"sandbox-gateway/internal/models"
	"sandbox-gateway/internal/store"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	ktesting "k8s.io/client-go/testing"
)

func TestCancelDelayedKubernetesWrite(t *testing.T) {
	for _, tc := range []struct {
		name, resource  string
		reinstall, keep bool
	}{
		{"secret", "secrets", false, false},
		{"volume", "persistentvolumeclaims", false, false},
		{"preserve", "deployments", true, true},
		{"wipe", "deployments", true, false},
		{"replace-volume", "persistentvolumeclaims", true, false},
		{"replace-secret", "secrets", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, _ := sharedService(t)
			ctx := t.Context()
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
			var late runtime.Object
			var resource schema.GroupVersionResource
			delay := func() {
				cs.PrependReactor("create", tc.resource, func(a ktesting.Action) (bool, runtime.Object, error) {
					resource = a.GetResource()
					late = a.(ktesting.CreateAction).GetObject().DeepCopyObject()
					return true, nil, apierrors.NewTimeoutError("late write", 1)
				})
			}
			if !tc.reinstall {
				delay()
			}
			sb, err := s.Create(ctx, CreateRequest{})
			if err != nil {
				t.Fatal(err)
			}
			if tc.reinstall {
				waitSvcRunning(t, s, sb.ID)
				if tc.resource == "secrets" {
					if err := cs.CoreV1().Secrets("sandboxes").Delete(ctx, "sbx-"+sb.ID+"-env", metav1.DeleteOptions{}); err != nil {
						t.Fatal(err)
					}
				}
				delay()
				if err := s.Reinstall(ctx, sb.ID, tc.keep); err != nil {
					t.Fatal(err)
				}
			}
			if err := s.Drain(ctx); err != nil || late == nil {
				t.Fatal("missing timed-out request", err)
			}
			peer := New(d, s.store, s.cfg)
			for range 2 {
				if err := peer.Destroy(ctx, sb.ID); !errors.Is(err, ErrDeleteAwaitingCreate) {
					t.Errorf("premature deletion acknowledgement: %v", err)
				}
			}
			if row, err := s.Get(sb.ID); err != nil || row.Status != models.StatusDeleting {
				t.Error("missing cancellation record", err)
			}
			peer.ReconcileOnStartup(ctx)
			if err := cs.Tracker().Create(resource, late, "sandboxes"); err != nil {
				t.Fatal(err)
			}
			for range 3 {
				peer.ReconcileOnStartup(ctx)
			}
			if _, err := s.Get(sb.ID); !errors.Is(err, store.ErrNotFound) {
				t.Error("cancellation not retired after matching commit", err)
			}
			if _, err := cs.Tracker().Get(resource, "sandboxes", late.(metav1.Object).GetName()); !apierrors.IsNotFound(err) {
				t.Error("late resource leaked", err)
			}
		})
	}
}

func TestCancelUnsentReinstall(t *testing.T) {
	s, _ := sharedService(t)
	ctx := t.Context()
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
	if err := s.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.Reinstall(ctx, sb.ID, true); err != nil {
		t.Fatal(err)
	}
	row, err := s.Get(sb.ID)
	if err != nil || !pendingReinstall(row) {
		t.Fatal("not in preparation", err)
	}
	if err := New(d, s.store, s.cfg).Destroy(ctx, sb.ID); err != nil {
		t.Fatal("unsent replacement delayed cleanup", err)
	}
}

func TestSecretOnlyOrphanRechecksOwner(t *testing.T) {
	s, _ := sharedService(t)
	ctx := t.Context()
	cs, d := poolCluster("original")
	s.drv = d
	s.cfg.Pool.Target = d.Target()
	if err := s.cfg.Pool.ValidateStore(ctx, s.store); err != nil {
		t.Fatal(err)
	}
	secrets := cs.CoreV1().Secrets("sandboxes")
	for _, id := range []string{"orphan", "managed", "foreign", "changed", "young"} {
		owner := "grasp-gateway"
		if id == "foreign" {
			owner = "other"
		}
		if id == "managed" {
			if err := s.store.Create(ctx, &models.Sandbox{ID: id, Name: id, Status: models.StatusCreating, Namespace: "sandboxes"}); err != nil {
				t.Fatal(err)
			}
		}
		ts := time.Now().Add(-time.Hour)
		if id == "young" {
			ts = time.Now()
		}
		_, err := secrets.Create(ctx, &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "sbx-" + id + "-env", Namespace: "sandboxes", CreationTimestamp: metav1.NewTime(ts), Labels: map[string]string{"app.kubernetes.io/managed-by": owner, "sandbox-gateway.io/id": id}}}, metav1.CreateOptions{})
		if err != nil {
			t.Fatal(err)
		}
	}
	s.cfg.OrphanGCMinAge = time.Minute
	cs.PrependReactor("get", "secrets", func(a ktesting.Action) (bool, runtime.Object, error) {
		if a.(ktesting.GetAction).GetName() != "sbx-changed-env" {
			return false, nil, nil
		}
		return true, &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "sbx-changed-env", Namespace: "sandboxes", Labels: map[string]string{"app.kubernetes.io/managed-by": "other", "sandbox-gateway.io/id": "changed"}}}, nil
	})
	if n, err := s.SweepOrphans(ctx); err != nil || n != 1 {
		t.Errorf("expected one eligible Secret, got %d %v", n, err)
	}
	for _, id := range []string{"orphan", "managed", "foreign", "changed", "young"} {
		_, err := cs.Tracker().Get(corev1.SchemeGroupVersion.WithResource("secrets"), "sandboxes", "sbx-"+id+"-env")
		if (id == "orphan") != apierrors.IsNotFound(err) {
			t.Error("unexpected remaining Secret", id, err)
		}
	}
}
