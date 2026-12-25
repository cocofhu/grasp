package service

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"sandbox-gateway/internal/driver"
	"sandbox-gateway/internal/driver/fake"
	k8sdriver "sandbox-gateway/internal/driver/kubernetes"
	"sandbox-gateway/internal/models"

	"gorm.io/gorm"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	clientfake "k8s.io/client-go/kubernetes/fake"
	ktesting "k8s.io/client-go/testing"
)

func poolCluster(uid string) (*clientfake.Clientset, *k8sdriver.Driver) {
	cs := clientfake.NewSimpleClientset(&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "sandboxes", UID: types.UID(uid)}})
	return cs, k8sdriver.NewFromClient(cs, k8sdriver.Options{Namespace: "sandboxes"})
}

func TestKubernetesLateReplacement(t *testing.T) {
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
	cs.PrependReactor("create", "deployments", func(a ktesting.Action) (bool, runtime.Object, error) {
		dep := a.(ktesting.CreateAction).GetObject().(*appsv1.Deployment)
		dep.Status.ReadyReplicas = 1
		calls++
		if calls == 1 {
			return false, nil, nil
		}
		late = dep.DeepCopy()
		return true, nil, context.DeadlineExceeded
	})
	sb, err := s.Create(ctx, CreateRequest{})
	if err != nil {
		t.Fatal(err)
	}
	waitSvcRunning(t, s, sb.ID)
	if err = s.Reinstall(ctx, sb.ID, true); err != nil {
		t.Fatal(err)
	}
	if err = s.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	row, err := s.Get(sb.ID)
	if err != nil || late == nil || !pendingReinstall(row) || row.Status == models.StatusRunning {
		t.Fatal("unconfirmed replacement was accepted", err)
	}
	peer := New(d, s.store, s.cfg)
	peer.ReconcileOnStartup(ctx)
	if err := cs.Tracker().Create(appsv1.SchemeGroupVersion.WithResource("deployments"), late, "sandboxes"); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		peer.ReconcileOnStartup(ctx)
	}
	current, err := s.Get(sb.ID)
	if err != nil {
		t.Fatal(err)
	}
	secret, err := cs.CoreV1().Secrets("sandboxes").Get(ctx, "sbx-"+sb.ID+"-env", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	env, err := current.Env()
	if err != nil || binding(env) == "" || binding(env) != binding(secret.StringData) || current.Status != models.StatusRunning || pendingReinstall(current) || current.Error != "" || calls != 2 {
		t.Fatalf("late replacement not confirmed exactly once: %s, creates=%d, err=%v", current.Status, calls, err)
	}
}

func TestPoolNamespaceUIDGuardsDeletion(t *testing.T) {
	s, _ := sharedService(t)
	ctx := t.Context()
	original, owner := poolCluster("A")
	s.drv = owner
	s.cfg.Pool.Target = owner.Target()
	if err := s.cfg.Pool.ValidateStore(ctx, s.store); err != nil {
		t.Fatal(err)
	}
	original.PrependReactor("create", "deployments", func(a ktesting.Action) (bool, runtime.Object, error) {
		a.(ktesting.CreateAction).GetObject().(*appsv1.Deployment).Status.ReadyReplicas = 1
		return false, nil, nil
	})
	sb, err := s.Create(ctx, CreateRequest{})
	if err != nil {
		t.Fatal(err)
	}
	waitSvcRunning(t, s, sb.ID)
	if err = s.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	for _, uid := range []string{"B", ""} {
		cs, d := poolCluster(uid)
		cfg := s.cfg
		cfg.Pool.Target = d.Target()
		if cfg.Pool.ValidateStore(ctx, s.store) == nil {
			t.Error("accepted unverified cluster")
		}
		peer := New(d, s.store, cfg)
		if peer.Reinstall(ctx, sb.ID, true) == nil || peer.Stop(ctx, sb.ID, 1) == nil {
			t.Error("accepted destructive work against unverified cluster")
		}
		if err := peer.Destroy(ctx, sb.ID); err == nil {
			t.Error("reported deletion on wrong cluster")
		}
		for _, act := range cs.Actions() {
			if act.GetVerb() == "delete" {
				t.Error("unexpected remote delete")
			}
		}
		row, err := s.Get(sb.ID)
		if err != nil || row.Status != models.StatusRunning {
			t.Fatal("lost shared record", err)
		}
	}
	if _, err := original.AppsV1().Deployments("sandboxes").Get(ctx, "sbx-"+sb.ID, metav1.GetOptions{}); err != nil {
		t.Fatal(err)
	}
	// Lose namespace access after Kubernetes reports deletion. Retain the
	// durable row until the same target can be verified again.
	lookups := 0
	original.PrependReactor("get", "namespaces", func(ktesting.Action) (bool, runtime.Object, error) {
		lookups++
		if lookups == 2 {
			return true, nil, errors.New("temporary namespace lookup failure")
		}
		return false, nil, nil
	})
	valid := New(owner, s.store, s.cfg)
	if valid.Destroy(ctx, sb.ID) == nil {
		t.Fatal("accepted unverified deletion")
	}
	if row, err := valid.Get(sb.ID); err != nil || row.Status != models.StatusDeleting {
		t.Fatal("unverified deletion lost durable state", err)
	}
	if err := valid.Destroy(ctx, sb.ID); err != nil {
		t.Fatal(err)
	}
}

func TestLocalReinstallRetriesFinalStatusWrite(t *testing.T) {
	s, base, db := provisioningService(t)
	ctx := t.Context()
	d := &replacementResult{Driver: base}
	s.drv = d
	sb, err := s.Create(ctx, CreateRequest{})
	if err != nil {
		t.Fatal(err)
	}
	waitSvcRunning(t, s, sb.ID)
	assertProvisioningFinished(t, s, sb.ID)
	var rejected atomic.Bool
	if err := db.Callback().Update().Before("gorm:update").Register("test:reject-running", func(tx *gorm.DB) {
		if row, ok := tx.Statement.Dest.(*models.Sandbox); ok && row.Status == models.StatusRunning && rejected.CompareAndSwap(false, true) {
			tx.AddError(errors.New("running write lost"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	if err = s.Reinstall(ctx, sb.ID, false); err != nil {
		t.Fatal(err)
	}
	assertProvisioningFinished(t, s, sb.ID)
	for range 3 {
		s.RetryReinstallProbes(ctx)
	}
	row, err := s.Get(sb.ID)
	if err != nil || !rejected.Load() || row.Status != models.StatusRunning || d.calls.Load() != 1 {
		t.Fatal("final write was not recovered without replay", err)
	}
	if ticket, running, err := s.PrepareFileStop(ctx, sb.ID); err != nil || !running || ticket == "" {
		t.Fatal("guest unable to save", err)
	}
}

type slowStartup struct{ *fake.Driver }

func (d *slowStartup) Status(ctx context.Context, id string) (driver.Status, error) {
	if id == "z-slow" {
		<-ctx.Done()
		return "", ctx.Err()
	}
	return d.Driver.Status(ctx, id)
}

func TestLocalStartupRevisitsUnscannedGuests(t *testing.T) {
	s, d, _ := provisioningService(t)
	ctx := t.Context()
	sb, err := s.Create(ctx, CreateRequest{})
	if err != nil {
		t.Fatal(err)
	}
	waitSvcRunning(t, s, sb.ID)
	assertProvisioningFinished(t, s, sb.ID)
	row, err := s.Get(sb.ID)
	if err != nil {
		t.Fatal(err)
	}
	spec, err := loadSpec(row)
	if err != nil {
		t.Fatal(err)
	}
	if err = saveIntent(row, spec, &reinstallPreparation{ID: "unfinished", PreviousStatus: models.StatusRunning}); err != nil {
		t.Fatal(err)
	}
	row.Status = models.StatusPulling
	if err = s.store.Save(ctx, row); err != nil {
		t.Fatal(err)
	}
	if err = s.store.Create(ctx, &models.Sandbox{ID: "z-slow", Status: models.StatusRunning}); err != nil {
		t.Fatal(err)
	}
	s.drv = &slowStartup{d}
	limited, cancel := context.WithTimeout(ctx, 150*time.Millisecond)
	defer cancel()
	s.ReconcileOnStartup(limited)
	if limited.Err() == nil {
		t.Fatal("first guest did not consume scan deadline")
	}
	s.drv = d
	for range 3 {
		s.RetryReinstallProbes(ctx)
	}
	current, err := s.Get(sb.ID)
	if err != nil || current.Status != models.StatusRunning || pendingReinstall(current) || current.EnvJSON != row.EnvJSON {
		t.Fatal("lost the unvisited preparation", err)
	}
}
