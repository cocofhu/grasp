package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"sandbox-gateway/internal/driver"
	"sandbox-gateway/internal/models"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	ktesting "k8s.io/client-go/testing"
)

func TestColdRepairAfterFailedRollout(t *testing.T) {
	for _, mode := range []string{"start", "preserve", "ready", "wrong-generation", "wrong-owner", "wrong-binding"} {
		t.Run(mode, func(t *testing.T) {
			ctx := t.Context()
			s, _ := sharedService(t)
			cs, d := poolCluster("original")
			s.drv = d
			s.cfg.Pool.Target = d.Target()
			if err := s.cfg.Pool.ValidateStore(ctx, s.store); err != nil {
				t.Fatal(err)
			}
			calls := 0
			cs.PrependReactor("create", "deployments", func(a ktesting.Action) (bool, runtime.Object, error) {
				dep := a.(ktesting.CreateAction).GetObject().(*appsv1.Deployment)
				calls++
				if calls == 2 {
					dep.UID, dep.ResourceVersion = "failed", "9"
					dep.Status.Conditions = []appsv1.DeploymentCondition{{Type: appsv1.DeploymentProgressing, Status: corev1.ConditionFalse, Reason: "ProgressDeadlineExceeded"}}
				} else {
					dep.Status.ReadyReplicas = 1
				}
				return false, nil, nil
			})
			sb, err := s.Create(ctx, CreateRequest{})
			if err != nil {
				t.Fatal(err)
			}
			id := sb.ID
			waitSvcRunning(t, s, id)
			ticket, active, err := s.PrepareFileStop(ctx, id)
			if err != nil || !active {
				t.Fatal(err)
			}
			if err := s.ConfirmFileStop(ctx, id, 1, ticket); err != nil {
				t.Fatal(err)
			}
			if err := s.StartPrepared(ctx, id, driver.StartOptions{}); err != nil {
				t.Fatal(err)
			}
			if err := s.Drain(ctx); err != nil {
				t.Fatal(err)
			}
			peer := New(d, s.store, s.cfg)
			if err := peer.Reinstall(ctx, id, true); err == nil {
				t.Fatal("accepted reinstall during confirmation")
			}
			peer.cfg.FinalizeTimeout = time.Nanosecond
			for range 3 {
				peer.ReconcileOnStartup(ctx)
			}
			peer.cfg.FinalizeTimeout = s.cfg.FinalizeTimeout
			row, err := peer.Get(id)
			if err != nil || row.Status != models.StatusError || !row.WorkloadReleased || !pendingCreate(row) || calls != 2 {
				t.Fatal("lost failed cold attempt", err)
			}
			if err := peer.Reinstall(ctx, id, false); err == nil {
				t.Fatal("allowed wipe before restore")
			}
			cs.ClearActions()
			deps := cs.AppsV1().Deployments("sandboxes")
			dep, err := deps.Get(ctx, "sbx-"+id, metav1.GetOptions{})
			if err != nil {
				t.Fatal(err)
			}
			switch mode {
			case "start":
				err = peer.StartPrepared(ctx, id, driver.StartOptions{RestoreEnv: map[string]string{"FRESH": "1"}})
			case "preserve":
				err = peer.Reinstall(ctx, id, true)
			default:
				switch mode {
				case "ready":
					dep.Status.ReadyReplicas = 1
				case "wrong-generation":
					dep.Spec.Template.Annotations["sandbox-gateway.io/create"] = "other"
				case "wrong-owner":
					dep.Labels["app.kubernetes.io/managed-by"] = "other"
				case "wrong-binding":
					secrets := cs.CoreV1().Secrets("sandboxes")
					sec, e := secrets.Get(ctx, "sbx-"+id+"-env", metav1.GetOptions{})
					if e != nil {
						t.Fatal(e)
					}
					sec.StringData["GRASP_RUNTIME_KEY"] = "wrong"
					if _, e = secrets.Update(ctx, sec, metav1.UpdateOptions{}); e != nil {
						t.Fatal(e)
					}
				}
				if _, err := deps.Update(ctx, dep, metav1.UpdateOptions{}); err != nil {
					t.Fatal(err)
				}
				if err := peer.Reinstall(ctx, id, true); err == nil {
					t.Fatal("reinstalled an ineligible workload")
				}
				err := peer.StartPrepared(ctx, id, driver.StartOptions{})
				if mode == "ready" {
					if row, e := peer.Get(id); err != nil || e != nil || row.Status != models.StatusRunning || row.WorkloadReleased {
						t.Fatal("missed late readiness", err, e)
					}
				} else if err == nil {
					t.Fatal("replaced an ineligible workload")
				}
				if calls != 2 {
					t.Fatal("replayed create")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if err := peer.Drain(ctx); err != nil {
				t.Fatal(err)
			}
			for _, a := range cs.Actions() {
				if a.GetVerb() == "delete" && a.GetResource().Resource == "persistentvolumeclaims" {
					t.Fatal("lost existing PVC")
				}
			}
			cur, err := peer.Poll(ctx, id)
			if err != nil || cur.Status != models.StatusRunning || cur.WorkloadReleased || pendingCreate(cur) || pendingReinstall(cur) || calls != 3 {
				t.Fatal("restore retry failed", calls, err)
			}
			env, err := cur.Env()
			if err != nil || binding(env) == mustBinding(t, row) || (mode == "start" && env["FRESH"] != "1") {
				t.Fatal("stale restore inputs", err)
			}
		})
	}
}

type slowCreateProbe struct {
	driver.Driver
	driver.CreateObserver
	probe func(context.Context) error
}

func (p slowCreateProbe) Target() driver.Target { return driver.TargetOf(p.Driver) }
func (p slowCreateProbe) ObserveCreate(ctx context.Context, _ driver.Spec) (*driver.Handle, error) {
	return nil, p.probe(ctx)
}

func TestPollReadbackAfterProbe(t *testing.T) {
	for _, mode := range []string{"slow", "caller-cancel", "read-failure"} {
		t.Run(mode, func(t *testing.T) {
			s, _, db := provisioningService(t)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			cs, d := poolCluster("original")
			s.drv = d
			s.cfg.Pool.Target = d.Target()
			if err := s.cfg.Pool.ValidateStore(ctx, s.store); err != nil {
				t.Fatal(err)
			}
			cs.PrependReactor("create", "deployments", func(ktesting.Action) (bool, runtime.Object, error) { return true, nil, context.DeadlineExceeded })
			sb, err := s.Create(ctx, CreateRequest{})
			if err != nil {
				t.Fatal(err)
			}
			if err := s.Drain(ctx); err != nil {
				t.Fatal(err)
			}
			probed := false
			if mode == "read-failure" {
				failFirstQuery(t, db, func() bool { return probed })
			}
			peer := New(slowCreateProbe{d, d, func(probe context.Context) error {
				probed = true
				switch mode {
				case "caller-cancel":
					cancel()
				case "slow":
					select {
					case <-probe.Done():
					case <-time.After(2500 * time.Millisecond):
						t.Error("probe exceeded budget")
					}
				}
				return probe.Err()
			}}, s.store, s.cfg)
			row, err := peer.Poll(ctx, sb.ID)
			if !probed {
				t.Fatal("missed observation")
			}
			switch mode {
			case "caller-cancel":
				if !errors.Is(err, context.Canceled) {
					t.Fatal("ignored cancellation", err)
				}
			case "read-failure":
				if err == nil || !strings.Contains(err.Error(), "temporary outage") {
					t.Fatal("ignored readback failure", err)
				}
			case "slow":
				if err != nil || row.Status != models.StatusCreating {
					t.Fatal("lost persisted state on slow observation", err)
				}
			}
		})
	}
}
