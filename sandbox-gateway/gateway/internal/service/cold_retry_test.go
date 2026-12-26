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
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	clientfake "k8s.io/client-go/kubernetes/fake"
	ktesting "k8s.io/client-go/testing"
)

func archivedCluster(t *testing.T) (*SandboxService, *clientfake.Clientset, string) {
	t.Helper()
	ctx := t.Context()
	s, cs := recoveryCluster(t)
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
	cs.ClearActions()
	return s, cs, id
}

func TestRetryColdPrerequisite(t *testing.T) {
	for _, resource := range []string{"secrets", "persistentvolumeclaims"} {
		for _, poll := range []bool{false, true} {
			name := resource + "/direct"
			if poll {
				name = resource + "/after-reconcile"
			}
			t.Run(name, func(t *testing.T) {
				ctx := t.Context()
				s, cs, id := archivedCluster(t)
				var late runtime.Object
				var gvr schema.GroupVersionResource
				cs.PrependReactor("create", resource, func(a ktesting.Action) (bool, runtime.Object, error) {
					if late != nil {
						return false, nil, nil
					}
					gvr = a.GetResource()
					late = a.(ktesting.CreateAction).GetObject().DeepCopyObject()
					return true, nil, context.DeadlineExceeded
				})
				if err := s.StartPrepared(ctx, id, driver.StartOptions{RuntimeURL: "https://runtime.invalid/expired"}); err != nil {
					t.Fatal(err)
				}
				if err := s.Drain(ctx); err != nil || late == nil {
					t.Fatal("prerequisite was not dispatched", err)
				}
				peer := New(s.drv, s.store, s.cfg)
				opts := driver.StartOptions{RuntimeURL: "https://runtime.invalid/fresh", RestoreEnv: map[string]string{"FRESH": "1"}}
				if err := peer.StartPrepared(ctx, id, opts); err == nil {
					t.Error("acknowledged start while waiting for prerequisite")
				}
				if err := cs.Tracker().Create(gvr, late, "sandboxes"); err != nil {
					t.Fatal(err)
				}
				if _, err := s.store.C.DB.ExecContext(ctx, "UPDATE sandboxes SET updated_at=now()-interval '1199 seconds' WHERE id=$1", id); err != nil {
					t.Fatal(err)
				}
				if poll {
					for range 3 {
						peer.ReconcileOnStartup(ctx)
					}
					row, err := peer.Poll(ctx, id)
					if err != nil || row.Status != models.StatusError || !row.WorkloadReleased {
						t.Error("did not expose retryable interruption", err)
					}
				}
				for _, a := range cs.Actions() {
					if a.Matches("create", "deployments") {
						t.Fatal("automatic replay")
					}
				}
				if err := peer.StartPrepared(ctx, id, opts); err != nil {
					t.Fatal(err)
				}
				if err := peer.Drain(ctx); err != nil {
					t.Fatal(err)
				}
				row, err := peer.Poll(ctx, id)
				if err != nil || row.Status != models.StatusRunning || row.WorkloadReleased {
					t.Fatal("start did not run", err)
				}
				env, err := row.Env()
				if err != nil || env["GRASP_RUNTIME_URL"] != opts.RuntimeURL || env["FRESH"] != "1" {
					t.Error("lost new inputs", err)
				}
				creates := 0
				for _, a := range cs.Actions() {
					if a.Matches("create", "deployments") {
						creates++
					}
				}
				if creates != 1 {
					t.Error("unexpected deployment requests", creates)
				}
			})
		}
	}
}

func TestColdRetryPreservesLateDeployment(t *testing.T) {
	checkLateColdRetry(t, true)
}

func TestColdRetryRepairsLateFailedRollout(t *testing.T) {
	checkLateColdRetry(t, false)
}

func checkLateColdRetry(t *testing.T, ready bool) {
	t.Helper()
	ctx := t.Context()
	s, cs, id := archivedCluster(t)
	var late *appsv1.Deployment
	cs.PrependReactor("create", "deployments", func(a ktesting.Action) (bool, runtime.Object, error) {
		if late != nil {
			return false, nil, nil
		}
		late = a.(ktesting.CreateAction).GetObject().(*appsv1.Deployment).DeepCopy()
		if ready {
			late.Status.ReadyReplicas = 1
		} else {
			late.Status.Conditions = []appsv1.DeploymentCondition{{Type: appsv1.DeploymentProgressing, Status: "False", Reason: "ProgressDeadlineExceeded"}}
		}
		late.ResourceVersion = "21"
		late.UID = "late-original"
		return true, nil, context.DeadlineExceeded
	})
	if err := s.StartPrepared(ctx, id, driver.StartOptions{RuntimeURL: "https://runtime.invalid/old"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Drain(ctx); err != nil || late == nil {
		t.Fatal("missing deployment", err)
	}
	peer := New(s.drv, s.store, s.cfg)
	peer.cfg.FinalizeTimeout = time.Nanosecond
	row, err := peer.Poll(ctx, id)
	if err != nil || row.Status != models.StatusError {
		t.Fatal("no failed allocation", err)
	}
	original := mustBinding(t, row)
	peer.cfg.FinalizeTimeout = s.cfg.FinalizeTimeout
	cs.ClearActions()
	committed := false
	cs.PrependReactor("get", "deployments", func(a ktesting.Action) (bool, runtime.Object, error) {
		if committed {
			return false, nil, nil
		}
		committed = true
		if err := cs.Tracker().Create(a.GetResource(), late, "sandboxes"); err != nil {
			return true, nil, err
		}
		return true, nil, apierrors.NewNotFound(appsv1.Resource("deployments"), late.Name)
	})
	if err := peer.StartPrepared(ctx, id, driver.StartOptions{RuntimeURL: "https://runtime.invalid/new", RestoreEnv: map[string]string{"DIFFERENT": "1"}}); err != nil {
		t.Fatal(err)
	}
	if err := peer.Drain(ctx); err != nil || !committed {
		t.Fatal(err)
	}
	if !ready {
		var deletes, creates int
		for _, a := range cs.Actions() {
			if a.Matches("delete", "persistentvolumeclaims") {
				t.Error("deleted the restore volume")
			}
			if a.Matches("create", "deployments") {
				creates++
			}
			if a.Matches("delete", "deployments") {
				deletes++
				p := a.(ktesting.DeleteAction).GetDeleteOptions().Preconditions
				if p == nil || p.UID == nil || *p.UID != "late-original" || p.ResourceVersion == nil || *p.ResourceVersion != "21" {
					t.Error("lost failed rollout identity")
				}
			}
		}
		cur, err := peer.Poll(ctx, id)
		if err != nil || cur.Status != models.StatusRunning || cur.WorkloadReleased || deletes != 1 || creates != 1 {
			t.Fatal("retry did not replace the failed workload", deletes, creates, err)
		}
		env, err := cur.Env()
		if err != nil || env["DIFFERENT"] != "1" || env["GRASP_RUNTIME_URL"] != "https://runtime.invalid/new" || mustBinding(t, cur) == original {
			t.Error("lost fresh inputs", err)
		}
		if err := New(s.drv, s.store, s.cfg).Destroy(ctx, id); err != nil {
			t.Fatal("waited for a conditionally removed deployment", err)
		}
		assertCleanupComplete(t, s, id)
		return
	}
	for _, a := range cs.Actions() {
		if a.GetVerb() == "delete" || a.GetVerb() == "create" || a.GetVerb() == "update" {
			t.Error("unexpected write after late readiness", a.GetVerb(), a.GetResource())
		}
	}
	cur, err := peer.Poll(ctx, id)
	if err != nil || cur.Status != models.StatusRunning || cur.WorkloadReleased || mustBinding(t, cur) != original {
		t.Error("did not adopt original", err)
	}
}

func TestColdReinstallNeedsFreshInputs(t *testing.T) {
	ctx := t.Context()
	s, cs, id := archivedCluster(t)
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
	if err := s.StartPrepared(ctx, id, driver.StartOptions{RuntimeURL: "https://runtime.invalid/expired"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	peer := New(s.drv, s.store, s.cfg)
	peer.cfg.FinalizeTimeout = time.Nanosecond
	row, err := peer.Poll(ctx, id)
	if err != nil || row.Status != models.StatusError {
		t.Fatal("no failed rollout", err)
	}
	peer.cfg.FinalizeTimeout = s.cfg.FinalizeTimeout
	cs.ClearActions()
	if err := peer.Reinstall(ctx, id, true); !errors.Is(err, ErrReinstallRejected) || !strings.Contains(err.Error(), "/start") {
		peer.Drain(ctx)
		t.Fatal("accepted stale download", err)
	}
	for _, a := range cs.Actions() {
		if a.GetVerb() == "delete" {
			t.Fatal("removed original before validation")
		}
	}
	opts := driver.StartOptions{RuntimeURL: "https://runtime.invalid/fresh", RuntimeHeaders: "renewed"}
	if err := peer.StartPrepared(ctx, id, opts); err != nil {
		t.Fatal(err)
	}
	if err := peer.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	sec, err := cs.CoreV1().Secrets("sandboxes").Get(ctx, "sbx-"+id+"-env", metav1.GetOptions{})
	if err != nil || sec.StringData["GRASP_RUNTIME_URL"] != opts.RuntimeURL || sec.StringData["SANDBOX_INJECT_HEADERS"] != opts.RuntimeHeaders {
		t.Error("bootstrap did not receive new grant", err)
	}
}
