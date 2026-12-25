package service

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"sandbox-gateway/internal/driver"
	"sandbox-gateway/internal/driver/fake"
	"sandbox-gateway/internal/models"
	"sandbox-gateway/internal/store"

	"github.com/cocofhu/grasp/link"
	"gorm.io/gorm"
	appsv1 "k8s.io/api/apps/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	ktesting "k8s.io/client-go/testing"
)

func TestKubernetesLateInitialCreate(t *testing.T) {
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
		late = a.(ktesting.CreateAction).GetObject().(*appsv1.Deployment).DeepCopy()
		late.Status.ReadyReplicas = 1
		calls++
		return true, nil, context.DeadlineExceeded
	})
	sb, err := s.Create(ctx, CreateRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	peer := New(d, s.store, s.cfg)
	// Exercise continued confirmation after the pollable window expires.
	peer.cfg.FinalizeTimeout = time.Nanosecond
	reject := func(reason string) {
		t.Helper()
		peer.ReconcileOnStartup(ctx)
		if row, e := peer.Get(sb.ID); e != nil || row.Status != models.StatusError {
			t.Fatal("accepted", reason, e)
		}
		if st, e := peer.Status(ctx, sb.ID); e == nil && st == driver.StatusRunning {
			t.Error("advertised", reason)
		}
	}
	reject("missing deployment")
	if err := peer.StartPrepared(ctx, sb.ID, driver.StartOptions{}); !errors.Is(err, errUnconfirmedCreate) {
		t.Error("unconfirmed start", err)
	}
	if err := peer.Stop(ctx, sb.ID, 1); !errors.Is(err, errUnconfirmedCreate) {
		t.Error("unconfirmed stop", err)
	}
	if late == nil {
		t.Fatal("deployment not attempted")
	}
	resource := appsv1.SchemeGroupVersion.WithResource("deployments")
	bad := late.DeepCopy()
	bad.Spec.Template.Annotations = nil
	if err := cs.Tracker().Create(resource, bad, "sandboxes"); err != nil {
		t.Fatal(err)
	}
	reject("foreign operation")
	unavailable := true
	cs.PrependReactor("get", "deployments", func(ktesting.Action) (bool, runtime.Object, error) {
		if unavailable {
			return true, nil, errors.New("temporary provider error")
		}
		return false, nil, nil
	})
	reject("temporary lookup failure")
	unavailable = false
	update := func(dep *appsv1.Deployment) {
		t.Helper()
		if err := cs.Tracker().Update(resource, dep, "sandboxes"); err != nil {
			t.Fatal(err)
		}
	}
	bad = late.DeepCopy()
	bad.Labels["app.kubernetes.io/managed-by"] = "other"
	update(bad)
	reject("foreign installation")
	bad = late.DeepCopy()
	bad.Status.ReadyReplicas = 0
	update(bad)
	reject("not ready")
	bad = late.DeepCopy()
	bad.Spec.Template.Spec.Containers[0].EnvFrom = nil
	update(bad)
	reject("unattached secret")
	update(late)
	secrets := cs.CoreV1().Secrets("sandboxes")
	secret, err := secrets.Get(ctx, "sbx-"+sb.ID+"-env", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	wrong := secret.DeepCopy()
	wrong.StringData[link.RuntimeKeyEnv] = "other"
	if _, err := secrets.Update(ctx, wrong, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	reject("foreign binding")
	secret.Data = make(map[string][]byte)
	for k, v := range secret.StringData {
		secret.Data[k] = []byte(v)
	}
	secret.StringData = nil
	if _, err := secrets.Update(ctx, secret, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		peer.ReconcileOnStartup(ctx)
	}
	row, err := peer.Get(sb.ID)
	if err != nil || row.Status != models.StatusRunning || row.Error != "" || row.Name != late.Name || calls != 1 {
		t.Fatal("late create did not converge", calls, err)
	}
}

func TestRunningGatewayRejectsNewNamespace(t *testing.T) {
	s, _ := sharedService(t)
	ctx := t.Context()
	cs, d := poolCluster("old")
	s.drv = d
	s.cfg.Pool.Target = d.Target()
	if err := s.cfg.Pool.ValidateStore(ctx, s.store); err != nil {
		t.Fatal(err)
	}
	if err := s.Ready(ctx); err != nil {
		t.Fatal(err)
	}
	ns := cs.CoreV1().Namespaces()
	n, err := ns.Get(ctx, "sandboxes", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	n.UID = "new"
	if _, err = ns.Update(ctx, n, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	cs.ClearActions()
	if s.Ready(ctx) == nil {
		t.Error("stale gateway is ready")
	}
	if _, err := s.Create(ctx, CreateRequest{}); err == nil {
		t.Error("accepted allocation after namespace recreation")
	}
	if err := s.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	if rows, err := s.List(ListFilter{}); err != nil || len(rows) != 0 {
		t.Error("persisted a new allocation", err)
	}
	for _, a := range cs.Actions() {
		if a.GetVerb() != "get" {
			t.Error("wrote", a.GetResource().Resource)
		}
	}
}

func failFirstQuery(t *testing.T, db *gorm.DB, when func() bool) {
	t.Helper()
	var failed atomic.Bool
	if err := db.Callback().Query().Before("gorm:query").Register("test:temporary-outage", func(tx *gorm.DB) {
		if when() && failed.CompareAndSwap(false, true) {
			tx.AddError(errors.New("temporary outage"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if !failed.Load() {
			t.Error("failure not exercised")
		}
	})
}

func TestLocalStartupInventoryRetries(t *testing.T) {
	s, d, db := provisioningService(t)
	ctx := t.Context()
	sb, err := s.Create(ctx, CreateRequest{})
	if err != nil {
		t.Fatal(err)
	}
	assertProvisioningFinished(t, s, sb.ID)
	row, err := s.Get(sb.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := saveIntent(row, *d.LastCreate(), &reinstallPreparation{ID: "pull", PreviousStatus: models.StatusRunning}); err != nil {
		t.Fatal(err)
	}
	row.Status = models.StatusPulling
	if err := s.store.Save(ctx, row); err != nil {
		t.Fatal(err)
	}
	peer := New(d, s.store, s.cfg)
	failFirstQuery(t, db, func() bool { return true })
	peer.ReconcileOnStartup(ctx)
	for range 3 {
		peer.RetryReinstallProbes(ctx)
	}
	if row, err := peer.Get(sb.ID); err != nil || row.Status != models.StatusRunning || pendingReinstall(row) {
		t.Error("missed crashed preparation", err)
	}
}

type unavailableDelete struct {
	*fake.Driver
	calls int
}

func (d *unavailableDelete) Destroy(ctx context.Context, id string) error {
	d.calls++
	if d.calls <= 2 {
		return errors.New("temporarily unavailable")
	}
	return d.Driver.Destroy(ctx, id)
}

func TestLocalDeletionRetriesWithoutOrphanGC(t *testing.T) {
	s, d, _ := provisioningService(t)
	ctx := t.Context()
	busy := &unavailableDelete{Driver: d}
	s.drv = busy
	sb, err := s.Create(ctx, CreateRequest{})
	if err != nil {
		t.Fatal(err)
	}
	assertProvisioningFinished(t, s, sb.ID)
	if err := s.Destroy(ctx, sb.ID); err == nil {
		t.Fatal("expected failure")
	}
	peer := New(busy, s.store, s.cfg)
	peer.ReconcileOnStartup(ctx)
	for range 3 {
		peer.RetryReinstallProbes(ctx)
	}
	if _, err := peer.Get(sb.ID); !errors.Is(err, store.ErrNotFound) || busy.calls != 3 {
		t.Error("deletion lost", busy.calls, err)
	}
}

func TestLocalRetryAfterCreateReloadError(t *testing.T) {
	s, d, db := provisioningService(t)
	ctx := t.Context()
	failFirstQuery(t, db, func() bool { return d.LastCreate() != nil })
	sb, err := s.Create(ctx, CreateRequest{})
	if err != nil {
		t.Fatal(err)
	}
	assertProvisioningFinished(t, s, sb.ID)
	first := d.LastCreate()
	if row, err := s.Get(sb.ID); err != nil || row.Status != models.StatusCreating || first == nil {
		t.Fatal("did not interrupt after create", err)
	}
	for range 3 {
		s.RetryReinstallProbes(ctx)
	}
	if row, err := s.Get(sb.ID); err != nil || row.Status != models.StatusRunning || first != d.LastCreate() {
		t.Error("missed read-only recovery", err)
	}
}
