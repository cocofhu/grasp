package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"sandbox-gateway/internal/driver"
	"sandbox-gateway/internal/models"
	"sandbox-gateway/internal/store"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	clientfake "k8s.io/client-go/kubernetes/fake"
	ktesting "k8s.io/client-go/testing"
)

type coldAttempts struct {
	owner      *SandboxService
	cs         *clientfake.Clientset
	id         string
	writes     []ktesting.CreateAction
	operations []string
}

func delayColdWrites(t *testing.T, resource string, count int) *coldAttempts {
	t.Helper()
	s, cs, id := archivedCluster(t)
	c := &coldAttempts{owner: s, cs: cs, id: id}
	c.delayWrites(resource, count)
	for i := range count {
		c.start(t)
		row, spec := c.saved(t)
		if len(c.writes) != i+1 || row.Status != models.StatusCreating || spec.CreateID == "" {
			t.Fatalf("missing dispatched write %d", i+1)
		}
		c.operations = append(c.operations, spec.CreateID)
		if i+1 < count {
			c.expire(t)
		}
	}
	cs.ClearActions()
	return c
}

func (c *coldAttempts) delayWrites(resource string, count int) {
	c.cs.PrependReactor("create", resource, func(a ktesting.Action) (bool, runtime.Object, error) {
		if len(c.writes) == count {
			return false, nil, nil
		}
		write := a.DeepCopy().(ktesting.CreateAction)
		meta := write.GetObject().(metav1.Object)
		meta.SetUID(types.UID([]string{"first", "second"}[len(c.writes)]))
		meta.SetResourceVersion("73")
		c.writes = append(c.writes, write)
		return true, nil, context.DeadlineExceeded
	})
}

func (c *coldAttempts) saved(t *testing.T) (*models.Sandbox, driver.Spec) {
	t.Helper()
	row, err := c.owner.Get(c.id)
	if err != nil {
		t.Fatal(err)
	}
	spec, err := loadSpec(row)
	if err != nil {
		t.Fatal(err)
	}
	return row, spec
}

func (c *coldAttempts) start(t *testing.T) {
	t.Helper()
	peer := recoveryReplica(t, c.owner, c.cs, replicaStore(t))
	if err := peer.StartPrepared(t.Context(), c.id, driver.StartOptions{Bootstrap: testBatch()}); err != nil {
		t.Fatal(err)
	}
	if err := peer.Drain(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func (c *coldAttempts) expire(t *testing.T) {
	t.Helper()
	peer := New(c.owner.drv, c.owner.store, c.owner.cfg)
	peer.cfg.FinalizeTimeout = time.Nanosecond
	row, err := peer.Poll(t.Context(), c.id)
	if err != nil || row.Status != models.StatusError || !row.WorkloadReleased {
		t.Fatal("cold restore did not become retryable", err)
	}
}

func (c *coldAttempts) commit(t *testing.T, index int) {
	t.Helper()
	w := c.writes[index]
	if err := c.cs.Tracker().Create(w.GetResource(), w.GetObject(), w.GetNamespace()); err != nil {
		t.Fatal(err)
	}
}

func (c *coldAttempts) checkRunning(t *testing.T, pending string) {
	t.Helper()
	row, spec := c.saved(t)
	if row.Status != models.StatusRunning || row.WorkloadReleased || spec.CreateID != "" {
		t.Fatalf("restore failed: %s %s", row.Status, row.Error)
	}
	if pending == "" {
		if spec.Previous != nil {
			t.Fatal("revived a confirmed request")
		}
	} else if spec.Previous == nil || len(spec.Previous.Earlier) != 1 || spec.Previous.Earlier[0].CreateID != pending {
		t.Fatal("did not retain exactly the unresolved POST")
	}
	dep, err := c.cs.AppsV1().Deployments("sandboxes").Get(t.Context(), "sbx-"+c.id, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	op := dep.Spec.Template.Annotations["sandbox-gateway.io/create"]
	for _, earlier := range c.operations {
		if op == "" || op == earlier {
			t.Fatal("adopted an earlier rollout")
		}
	}
	for _, a := range c.cs.Actions() {
		if a.Matches("delete", "persistentvolumeclaims") || a.Matches("delete", "secrets") {
			t.Fatal("removed a retained prerequisite")
		}
	}
}

func (c *coldAttempts) cancel(t *testing.T, outstanding int) {
	t.Helper()
	ctx := t.Context()
	err := c.owner.Destroy(ctx, c.id)
	if outstanding < 0 {
		if err != nil {
			t.Fatal("waited again for a settled request", err)
		}
	} else {
		if !errors.Is(err, ErrDeleteAwaitingCreate) {
			t.Fatal("did not wait for outstanding request", err)
		}
		if row, err := c.owner.Get(c.id); err != nil || row.Status != models.StatusDeleting {
			t.Fatal("lost deletion intent", err)
		}
		if rows, err := c.owner.drv.List(ctx); err != nil || len(rows) != 0 {
			t.Fatal("committed resource survived", len(rows), err)
		}
		c.commit(t, outstanding)
		recoveryReplica(t, c.owner, c.cs, replicaStore(t)).ReconcileOnStartup(ctx)
	}
	assertCleanupComplete(t, c.owner, c.id)
}

// Both requests leave the API server without a response. Either one can
// still win the name when cancellation starts, including a prerequisite.
func TestColdRestoreTracksBothWrites(t *testing.T) {
	for _, resource := range []string{"deployments", "secrets", "persistentvolumeclaims"} {
		for _, first := range []int{0, 1} {
			t.Run(resource+"/"+[]string{"old-first", "new-first"}[first], func(t *testing.T) {
				c := delayColdWrites(t, resource, 2)
				c.commit(t, first)
				c.cancel(t, 1-first)
			})
		}
	}
}

func TestColdEarlierCommitBeforeRetry(t *testing.T) {
	for _, tc := range []struct {
		name, resource string
		ready          bool
	}{
		{"secret", "secrets", false},
		{"volume", "persistentvolumeclaims", false},
		{"ready", "deployments", true},
		{"unready", "deployments", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := delayColdWrites(t, tc.resource, 2)
			if tc.ready {
				c.writes[0].GetObject().(*appsv1.Deployment).Status.ReadyReplicas = 1
			}
			c.commit(t, 0)
			before, err := c.owner.Poll(t.Context(), c.id)
			if err != nil || before.Status != models.StatusCreating {
				t.Fatal("earlier write confirmed current attempt", err)
			}
			if tc.resource != "deployments" {
				if err := c.owner.StartPrepared(t.Context(), c.id, driver.StartOptions{}); !errors.Is(err, ErrRestorePending) {
					t.Fatal("prematurely retried the second write", err)
				}
			}
			c.expire(t)
			c.start(t)
			c.checkRunning(t, c.operations[1])
			after, _ := c.saved(t)
			if mustBinding(t, before) == mustBinding(t, after) {
				t.Fatal("did not issue a new binding")
			}
			if tc.resource != "secrets" {
				c.checkVolume(t)
			}
			c.cancel(t, 1)
		})
	}
}

// The second operation only attempts a conditional Secret update. Its
// timeout leaves the first binding and the workspace intact.
func delayedDeploymentBeforeSecretUpdate(t *testing.T, ready bool) (*coldAttempts, string) {
	t.Helper()
	c := delayColdWrites(t, "deployments", 1)
	c.expire(t)
	first, _ := c.saved(t)
	var update *corev1.Secret
	c.cs.PrependReactor("update", "secrets", func(a ktesting.Action) (bool, runtime.Object, error) {
		if update != nil {
			return false, nil, nil
		}
		update = a.(ktesting.UpdateAction).GetObject().(*corev1.Secret).DeepCopy()
		return true, nil, context.DeadlineExceeded
	})
	c.start(t)
	second, spec := c.saved(t)
	if update == nil || update.UID != "original-secrets" || update.ResourceVersion != "4" ||
		spec.PendingResource != "secrets" || spec.PendingUID != string(update.UID) ||
		spec.CreateID == "" || spec.CreateID == c.operations[0] || spec.CreateID != update.Annotations["sandbox-gateway.io/create"] {
		t.Fatal("did not checkpoint the second operation's conditional update")
	}
	if spec.Previous == nil || len(spec.Previous.Earlier) != 1 || spec.Previous.Earlier[0].CreateID != c.operations[0] ||
		mustBinding(t, first) == mustBinding(t, second) {
		t.Fatal("lost the first request or did not rotate the second binding")
	}
	c.operations = append(c.operations, spec.CreateID)
	if ready {
		c.writes[0].GetObject().(*appsv1.Deployment).Status.ReadyReplicas = 1
	}
	c.commit(t, 0)
	c.expire(t)
	c.cs.ClearActions()
	return c, mustBinding(t, first)
}

func TestColdEarlierDeploymentBeforeSecretUpdate(t *testing.T) {
	for _, ready := range []bool{true, false} {
		t.Run(map[bool]string{true: "ready", false: "unready"}[ready], func(t *testing.T) {
			c, first := delayedDeploymentBeforeSecretUpdate(t, ready)
			before, _ := c.saved(t)
			deleted := c.trackRepair(t, 2)
			c.start(t)
			if !deleted() {
				t.Fatal("did not conditionally remove the first deployment")
			}
			c.checkRunning(t, c.operations[1])
			c.checkVolume(t)
			after, spec := c.saved(t)
			if got := mustBinding(t, after); got == first || got == mustBinding(t, before) {
				t.Fatal("reused the binding of an earlier attempt")
			}
			pending := spec.Previous.Earlier[0]
			if pending.Resource != "secrets" || pending.UID != "original-secrets" {
				t.Fatal("lost the conditional update identity")
			}
			// Removing this UID fences the update. It cannot recreate a Secret.
			c.cancel(t, -1)
		})
	}
}

func TestColdEarlierDeploymentRejectsChangedSecret(t *testing.T) {
	for _, mode := range []string{"owner", "operation", "uid", "version", "binding", "servers"} {
		t.Run(mode, func(t *testing.T) {
			c, _ := delayedDeploymentBeforeSecretUpdate(t, true)
			ctx := t.Context()
			before, second := c.saved(t)
			secrets := c.cs.CoreV1().Secrets("sandboxes")
			secret, err := secrets.Get(ctx, "sbx-"+c.id+"-env", metav1.GetOptions{})
			if err != nil {
				t.Fatal(err)
			}
			switch mode {
			case "owner":
				secret.Labels["app.kubernetes.io/managed-by"] = "foreign"
			case "operation":
				secret.Annotations["sandbox-gateway.io/create"] = "another"
			case "uid":
				secret.UID = "different"
			case "version":
				secret.ResourceVersion = "5"
			case "binding":
				// Even a valid new key cannot authenticate the old operation.
				secret.StringData["GRASP_RUNTIME_KEY"] = second.Env["GRASP_RUNTIME_KEY"]
			case "servers":
				secret.StringData["GRASP_RUNTIME_SERVERS"] = "https://wrong.invalid"
			}
			if _, err := secrets.Update(ctx, secret, metav1.UpdateOptions{}); err != nil {
				t.Fatal(err)
			}
			c.cs.ClearActions()
			if err := c.owner.StartPrepared(ctx, c.id, driver.StartOptions{Bootstrap: testBatch()}); err == nil {
				t.Fatal("accepted an unverified old binding")
			}
			after, _ := c.saved(t)
			if after.SpecJSON != before.SpecJSON || after.EnvJSON != before.EnvJSON || after.Status != models.StatusError {
				t.Fatal("changed the interrupted restore")
			}
			for _, a := range c.cs.Actions() {
				if a.GetVerb() != "get" {
					t.Fatal("modified an unverified workload", a.GetVerb())
				}
			}
		})
	}
}

func TestColdEarlierDeploymentInterruptedRepair(t *testing.T) {
	for _, mode := range []string{"cancel", "retry"} {
		t.Run(mode, func(t *testing.T) {
			c, _ := delayedDeploymentBeforeSecretUpdate(t, false)
			fail := true
			c.cs.PrependReactor("delete", "deployments", func(a ktesting.Action) (bool, runtime.Object, error) {
				if !fail {
					return false, nil, nil
				}
				fail = false
				return true, nil, apierrors.NewServiceUnavailable("removal unavailable")
			})
			c.start(t)
			if row, spec := c.saved(t); fail || row.Status != models.StatusError || spec.PendingUID != "original-secrets" {
				t.Fatal("did not keep the unresolved update across a failed removal")
			}
			c.checkConfirmation(t, 2)
			c.checkVolume(t)
			if mode == "retry" {
				c.start(t)
				c.checkRunning(t, c.operations[1])
			}
			c.cancel(t, -1)
		})
	}
}

func (c *coldAttempts) checkVolume(t *testing.T) {
	t.Helper()
	want := types.UID("original-persistentvolumeclaims")
	if _, ok := c.writes[0].GetObject().(*corev1.PersistentVolumeClaim); ok {
		want = "first"
	}
	pvc, err := c.cs.CoreV1().PersistentVolumeClaims("sandboxes").Get(t.Context(), "sbx-"+c.id+"-data", metav1.GetOptions{})
	if err != nil || pvc.UID != want {
		t.Fatal("lost the original workspace", err)
	}
}

// Read through another connection while the client is about to erase the
// only evidence. The active request can be distinct from the one being removed.
func TestColdRepairConfirmationPrecedesRemoval(t *testing.T) {
	for _, mode := range []string{"current", "earlier", "after-miss", "checkpoint-failure"} {
		t.Run(mode, func(t *testing.T) {
			count := 2
			if mode == "current" {
				count = 1
			}
			c := delayColdWrites(t, "deployments", count)
			c.expire(t)
			c.commit(t, 0)
			if mode == "after-miss" || mode == "checkpoint-failure" {
				c.hideFirstRead(t, mode == "checkpoint-failure")
			}
			checkDelete := c.trackRepair(t, count)
			c.start(t)
			deleted := checkDelete()
			if mode == "checkpoint-failure" {
				row, spec := c.saved(t)
				if deleted || row.Status != models.StatusError || spec.Previous == nil || len(spec.Previous.Earlier) != 1 {
					t.Fatal("lost evidence after rejected checkpoint")
				}
				c.cancel(t, 1)
				return
			}
			if !deleted {
				t.Fatal("no conditional removal")
			}
			if count == 1 {
				c.cancel(t, -1)
			} else {
				c.cancel(t, 1)
			}
		})
	}
}

func (c *coldAttempts) trackRepair(t *testing.T, count int) func() bool {
	t.Helper()
	active, deleted := true, false
	c.cs.PrependReactor("delete", "deployments", func(a ktesting.Action) (bool, runtime.Object, error) {
		if active {
			deleted = true
			pre := a.(ktesting.DeleteAction).GetDeleteOptions().Preconditions
			if pre == nil || pre.UID == nil || *pre.UID != "first" || pre.ResourceVersion == nil || *pre.ResourceVersion != "73" {
				t.Error("missing conditional deletion")
			}
			c.checkConfirmation(t, count)
		}
		return false, nil, nil
	})
	return func() bool {
		active = false
		return deleted
	}
}

func (c *coldAttempts) checkConfirmation(t *testing.T, count int) {
	t.Helper()
	row, err := c.owner.Get(c.id)
	if err != nil {
		t.Error(err)
		return
	}
	spec, err := loadSpec(row)
	if err != nil || spec.Previous == nil || spec.Previous.Resources[""].UID != "first" || len(spec.Previous.Earlier) != 0 {
		t.Error("missing durable confirmation before removal", err)
		return
	}
	if count == 1 {
		if spec.Previous.Completed == nil || spec.Previous.Completed.CreateID != c.operations[0] {
			t.Error("did not settle the observed operation")
		}
	} else if spec.CreateID != c.operations[1] || spec.Previous.Completed != nil {
		t.Error("settled an unobserved operation")
	}
}

func (c *coldAttempts) hideFirstRead(t *testing.T, rejectCheckpoint bool) {
	t.Helper()
	reads := 0
	c.cs.PrependReactor("get", "deployments", func(a ktesting.Action) (bool, runtime.Object, error) {
		reads++
		if reads == 1 {
			return true, nil, apierrors.NewNotFound(appsv1.Resource("deployments"), "sbx-"+c.id)
		}
		if rejectCheckpoint && reads == 2 {
			_, err := c.owner.store.C.DB.ExecContext(t.Context(), "ALTER TABLE sandboxes ADD CONSTRAINT reject_repair CHECK(status <> 'creating') NOT VALID")
			if err != nil {
				t.Error(err)
			}
		}
		return false, nil, nil
	})
}

func TestColdRetryAfterInventoryOutage(t *testing.T) {
	for _, count := range []int{1, 2} {
		t.Run([]string{"current", "earlier"}[count-1], func(t *testing.T) {
			c := delayColdWrites(t, "deployments", count)
			c.expire(t)
			c.commit(t, 0)
			deleted, outage := false, false
			c.cs.PrependReactor("delete", "deployments", func(ktesting.Action) (bool, runtime.Object, error) {
				deleted = true
				return false, nil, nil
			})
			c.cs.PrependReactor("get", "secrets", func(ktesting.Action) (bool, runtime.Object, error) {
				if deleted && !outage {
					outage = true
					return true, nil, apierrors.NewServiceUnavailable("inventory offline")
				}
				return false, nil, nil
			})
			c.start(t)
			if row, _ := c.saved(t); !outage || row.Status != models.StatusError || !row.WorkloadReleased {
				t.Fatal("did not stop on the inventory outage")
			}
			c.checkConfirmation(t, count)
			c.checkVolume(t)
			c.start(t)
			if count == 1 {
				c.checkRunning(t, "")
				c.cancel(t, -1)
			} else {
				c.checkRunning(t, c.operations[1])
				c.cancel(t, 1)
			}
		})
	}
}

func TestColdNormalAndLatestReady(t *testing.T) {
	for _, mode := range []string{"normal", "latest-ready"} {
		t.Run(mode, func(t *testing.T) {
			if mode == "normal" {
				c := delayColdWrites(t, "deployments", 0)
				c.start(t)
				c.checkRunning(t, "")
				c.cancel(t, -1)
				return
			}
			c := delayColdWrites(t, "deployments", 2)
			c.expire(t)
			before, _ := c.saved(t)
			c.writes[1].GetObject().(*appsv1.Deployment).Status.ReadyReplicas = 1
			c.commit(t, 1)
			c.start(t)
			after, spec := c.saved(t)
			if after.Status != models.StatusRunning || after.WorkloadReleased || mustBinding(t, before) != mustBinding(t, after) {
				t.Fatal("did not adopt the latest ready deployment")
			}
			if spec.Previous == nil || len(spec.Previous.Earlier) != 1 || spec.Previous.Earlier[0].CreateID != c.operations[0] {
				t.Fatal("forgot the first request")
			}
			for _, a := range c.cs.Actions() {
				if a.GetVerb() != "get" {
					t.Fatal("modified the latest ready deployment", a.GetVerb())
				}
			}
			c.cancel(t, 0)
		})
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

func TestFailedArchiveCollectsEarlierWrites(t *testing.T) {
	for _, mode := range []string{"conflict", "rejected", "reinstall"} {
		t.Run(mode, func(t *testing.T) {
			c := failedArchive(t, mode)
			ctx := t.Context()
			before, _ := c.saved(t)
			if mode == "conflict" {
				c.owner.RetryReinstallProbes(ctx)
			} else {
				peer := recoveryReplica(t, c.owner, c.cs, store.New(replicaDB(t)))
				peer.ReconcileOnStartup(ctx)
				c.commit(t, 0)
				peer.RetryReinstallProbes(ctx)
			}
			c.checkArchiveCleanup(t, before)
			c.startLocal(t)
			c.checkRunning(t, "")
			c.checkVolume(t)
			c.cancel(t, -1)
		})
	}
}

func (c *coldAttempts) startLocal(t *testing.T) {
	t.Helper()
	if err := c.owner.StartPrepared(t.Context(), c.id, driver.StartOptions{Bootstrap: testBatch()}); err != nil {
		t.Fatal(err)
	}
	assertProvisioningFinished(t, c.owner, c.id)
}

// The first Deployment POST can acquire the name during the next POST
// or after admission has already rejected the new operation.
func failedArchive(t *testing.T, mode string) *coldAttempts {
	t.Helper()
	ctx := t.Context()
	s, _, _ := provisioningService(t)
	cs := attachRecoveryCluster(t, s)
	sb, err := s.Create(ctx, CreateRequest{Image: "plain-fixture"})
	if err != nil {
		t.Fatal(err)
	}
	poolDelivery(t, s, "https://pool.invalid", "http://reader.invalid")
	c := &coldAttempts{owner: s, cs: cs, id: sb.ID}
	waitSvcRunning(t, s, c.id)
	c.delayWrites("deployments", 1)
	if mode == "reinstall" {
		for range 2 {
			if err := s.Reinstall(ctx, c.id, true); err != nil {
				t.Fatal(err)
			}
			assertProvisioningFinished(t, s, c.id)
		}
	}
	ticket, active, err := s.PrepareFileStop(ctx, c.id)
	if err != nil || !active {
		t.Fatal("missing running workload", err)
	}
	if err := s.ConfirmFileStop(ctx, c.id, 1, ticket); err != nil {
		t.Fatal(err)
	}
	if mode != "reinstall" {
		c.startLocal(t)
		c.expire(t)
	}
	if len(c.writes) != 1 {
		t.Fatal("missing earlier Deployment request")
	}
	c.writes[0].GetObject().(*appsv1.Deployment).Status.ReadyReplicas = 1
	// A fresh owner has no local retry left over from the first timeout.
	c.owner = recoveryReplica(t, s, cs, store.New(replicaDB(t)))
	c.rejectRestore(t, mode == "conflict")
	cs.ClearActions()
	return c
}

func (c *coldAttempts) rejectRestore(t *testing.T, conflict bool) {
	t.Helper()
	once := true
	c.cs.PrependReactor("create", "deployments", func(ktesting.Action) (bool, runtime.Object, error) {
		if !once {
			return false, nil, nil
		}
		once = false
		if conflict {
			w := c.writes[0]
			if err := c.cs.Tracker().Create(w.GetResource(), w.GetObject(), w.GetNamespace()); err != nil {
				return true, nil, err
			}
			return false, nil, nil
		}
		return true, nil, apierrors.NewBadRequest("restore denied")
	})
	c.startLocal(t)
	row, spec := c.saved(t)
	want := "restore denied"
	if conflict {
		want = "already exists"
	}
	if once || row.Status != models.StatusError || !row.WorkloadReleased || !strings.Contains(row.Error, want) {
		t.Fatalf("expected definitive restore failure, got %s %s", row.Status, row.Error)
	}
	if spec.CreateID != "" || spec.ReinstallID != "" || spec.Previous == nil || spec.Previous.Completed == nil || len(spec.Previous.Earlier) != 1 {
		t.Fatal("expected only the earlier write to remain outstanding")
	}
	c.operations = []string{spec.Previous.Earlier[0].CreateID, spec.Previous.Completed.CreateID}
}

func (c *coldAttempts) checkArchiveCleanup(t *testing.T, before *models.Sandbox) {
	t.Helper()
	ctx := t.Context()
	deps := c.cs.AppsV1().Deployments("sandboxes")
	if _, err := deps.Get(ctx, "sbx-"+c.id, metav1.GetOptions{}); !apierrors.IsNotFound(err) {
		t.Fatal("late Deployment survived archive reconciliation", err)
	}
	settled, _ := c.saved(t)
	for range 2 {
		c.owner.ReconcileOnStartup(ctx)
	}
	row, _ := c.saved(t)
	if row.Status != models.StatusError || !row.WorkloadReleased || row.Error != before.Error || row.EnvJSON != before.EnvJSON {
		t.Fatal("recovery changed the original failure or binding")
	}
	if !row.UpdatedAt.Equal(settled.UpdatedAt) || row.SpecJSON != settled.SpecJSON {
		t.Fatal("repeated recovery rewrote the failed archive")
	}
	c.checkVolume(t)
	removed := 0
	for _, a := range c.cs.Actions() {
		if a.Matches("delete", "deployments") {
			removed++
			p := a.(ktesting.DeleteAction).GetDeleteOptions().Preconditions
			if p == nil || p.UID == nil || *p.UID != "first" || p.ResourceVersion == nil || *p.ResourceVersion != "73" {
				t.Fatal("missing conditional deletion")
			}
		} else if a.GetVerb() != "get" {
			t.Fatal("unexpected archive mutation", a.GetVerb(), a.GetResource())
		}
	}
	if removed != 1 {
		t.Fatal("unexpected Deployment deletion count", removed)
	}
}

func TestFailedArchiveCleanupGuards(t *testing.T) {
	for _, mode := range []string{"operation", "instance", "checkpoint", "version"} {
		t.Run(mode, func(t *testing.T) {
			c := failedArchive(t, "rejected")
			ctx := t.Context()
			before, spec := c.saved(t)
			db := replicaDB(t)
			peer := recoveryReplica(t, c.owner, c.cs, store.New(db))
			dep := c.writes[0].GetObject().(*appsv1.Deployment)
			switch mode {
			case "operation":
				dep.Spec.Template.Annotations["sandbox-gateway.io/create"] = spec.Previous.Completed.CreateID
			case "instance":
				dep.Spec.Template.Labels["sandbox-gateway.io/id"] = "another-sandbox"
			case "checkpoint":
				if err := db.Exec("ALTER TABLE sandboxes ADD CONSTRAINT reject_progress CHECK (false) NOT VALID").Error; err != nil {
					t.Fatal(err)
				}
			case "version":
				dep.ResourceVersion = ""
			}
			c.commit(t, 0)
			peer.ReconcileOnStartup(ctx)
			row, _ := c.saved(t)
			if !row.UpdatedAt.Equal(before.UpdatedAt) || row.SpecJSON != before.SpecJSON || row.Error != before.Error {
				t.Fatal("changed an unconfirmed archive")
			}
			for _, a := range c.cs.Actions() {
				if a.GetVerb() != "get" {
					t.Fatal("mutated an unconfirmed workload", a.GetVerb(), a.GetResource())
				}
			}
		})
	}
}

func TestFailedArchiveRetriesPinnedDeployment(t *testing.T) {
	c := failedArchive(t, "conflict")
	ctx := t.Context()
	before, _ := c.saved(t)
	peer := recoveryReplica(t, c.owner, c.cs, store.New(replicaDB(t)))
	first := true
	c.cs.PrependReactor("delete", "deployments", func(ktesting.Action) (bool, runtime.Object, error) {
		if !first {
			return false, nil, nil
		}
		first = false
		return true, nil, apierrors.NewServiceUnavailable("delete interrupted")
	})
	peer.ReconcileOnStartup(ctx)
	row, spec := c.saved(t)
	if first || row.Error != before.Error || spec.Previous == nil || len(spec.Previous.Earlier) != 0 || spec.Previous.Resources[""].UID != "first" {
		t.Fatal("missing durable evidence after failed deletion")
	}
	deps := c.cs.AppsV1().Deployments("sandboxes")
	dep := c.writes[0].GetObject().(*appsv1.Deployment).DeepCopy()
	dep.UID = "another-uid"
	if _, err := deps.Update(ctx, dep, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	peer.RetryReinstallProbes(ctx)
	if _, err := deps.Get(ctx, dep.Name, metav1.GetOptions{}); err != nil {
		t.Fatal("removed a different instance after name reuse", err)
	}
	dep.UID = "first"
	if _, err := deps.Update(ctx, dep, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	c.cs.ClearActions()
	c.owner.ReconcileOnStartup(ctx)
	c.checkArchiveCleanup(t, before)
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
	fresh := driver.StartOptions{Bootstrap: testBatch()}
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
