package kubernetes

import (
	"errors"
	"testing"

	"sandbox-gateway/internal/driver"

	"github.com/cocofhu/grasp/link"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
	ktesting "k8s.io/client-go/testing"
)

func boundGateway(t *testing.T) (*Driver, *fake.Clientset, driver.Spec) {
	t.Helper()
	cs := fake.NewSimpleClientset(&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "guests", UID: "first"}})
	d := NewFromClient(cs, Options{Namespace: "guests", InstallationID: "installation"})
	if uid, err := d.Target().NamespaceIdentity.NamespaceUID(t.Context()); err != nil || uid != "first" {
		t.Fatal(uid, err)
	}
	return d, cs, driver.Spec{ID: "guest", Image: "runtime", CreateID: "initial", WorkspaceDir: "/work", Env: map[string]string{link.RunnerKeyEnv: "binding", link.InstanceEnv: "guest", link.PoolEnv: "pool", link.GatewayEnv: "wss://pool.test/runner", link.GenerationEnv: "initial"}}
}

func TestCreateChecksIdentityAtEachStep(t *testing.T) {
	for lookup, resource := range []string{"namespaces", "secrets", "persistentvolumeclaims", "deployments"} {
		t.Run(resource, func(t *testing.T) {
			d, cs, spec := boundGateway(t)
			ctx := t.Context()
			reads := 0
			cs.PrependReactor("get", "namespaces", func(ktesting.Action) (bool, runtime.Object, error) {
				reads++
				if reads <= lookup {
					return false, nil, nil
				}
				return true, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "guests", UID: "second"}}, nil
			})
			if _, err := d.Create(ctx, spec); err == nil {
				t.Fatal("continued allocating after a UID change")
			}
			if reads != lookup+1 {
				t.Fatal("wrong step", reads)
			}
			for _, a := range cs.Actions() {
				if a.GetResource().Resource == resource && a.GetVerb() != "get" {
					t.Fatal("wrote to new namespace", a.GetVerb())
				}
			}
			if err := d.Start(ctx, spec.ID); err == nil {
				t.Error("accepted start after UID change")
			}
		})
	}
	d, cs, spec := boundGateway(t)
	ns := cs.CoreV1().Namespaces()
	ctx := t.Context()
	if err := ns.Delete(ctx, "guests", metav1.DeleteOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Create(ctx, spec); err == nil {
		t.Error("recreated missing namespace")
	}
	if _, err := d.NamespaceUID(ctx); err == nil {
		t.Error("accepted missing identity")
	}
	if _, err := ns.Create(ctx, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "guests"}}, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := d.NamespaceUID(ctx); err == nil {
		t.Error("accepted empty identity")
	}
}

func TestColdCheckpointRechecksNamespace(t *testing.T) {
	for _, resource := range []string{secretResource, volumeResource, "deployments"} {
		t.Run(resource, func(t *testing.T) {
			d, cs, spec := boundGateway(t)
			ctx := t.Context()
			changed := false
			_, err := d.CreateTracked(ctx, spec, func(target, uid string) error {
				if target == "" {
					target = "deployments"
				}
				if target == resource {
					ns := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "guests", UID: "second"}}
					if _, err := cs.CoreV1().Namespaces().Update(ctx, ns, metav1.UpdateOptions{}); err != nil {
						t.Fatal(err)
					}
					changed = true
				}
				return nil
			})
			if !changed || err == nil {
				t.Fatal("lost namespace binding during checkpoint", err)
			}
			for _, a := range cs.Actions() {
				if a.Matches("create", resource) || a.Matches("update", resource) {
					t.Fatal("wrote to replacement namespace", resource)
				}
			}
		})
	}
}

func TestObserveInitialDeployment(t *testing.T) {
	d, cs, spec := boundGateway(t)
	ctx := t.Context()
	observe := func(confirmed, failed bool) {
		t.Helper()
		h, err := d.ObserveCreate(ctx, spec)
		if (h != nil) != confirmed || (err != nil) != failed {
			t.Fatalf("confirmed=%t err=%v", h != nil, err)
		}
	}
	observe(false, false)
	if _, err := d.Create(ctx, spec); err != nil {
		t.Fatal(err)
	}
	observe(false, false)
	deps := cs.AppsV1().Deployments("guests")
	dep, err := deps.Get(ctx, d.resourceName(spec.ID), metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	dep.Status.ReadyReplicas = 1
	dep.Generation = 3
	set := func(v *appsv1.Deployment) {
		t.Helper()
		if _, err := deps.Update(ctx, v, metav1.UpdateOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	set(dep)
	observe(false, false)
	dep.Status.ObservedGeneration = 3
	set(dep)
	observe(true, false)
	for _, mutate := range []func(*corev1.Container){
		func(c *corev1.Container) { c.Name = "sidecar" },
		func(c *corev1.Container) { c.EnvFrom[0].Prefix = "OTHER_" },
		func(c *corev1.Container) {
			c.Env = append(c.Env, corev1.EnvVar{Name: link.InstanceEnv, Value: "other"})
		},
	} {
		bad := dep.DeepCopy()
		mutate(&bad.Spec.Template.Spec.Containers[0])
		set(bad)
		observe(false, false)
	}
	set(dep)
	other := spec
	other.CreateID = "second"
	if err := d.ensureDeployment(ctx, other, d.resolveResources(spec.Resources)); err == nil {
		t.Error("overwrote a previous allocation")
	}
	observe(true, false)
	secrets := cs.CoreV1().Secrets("guests")
	secret, err := secrets.Get(ctx, d.secretName(spec.ID), metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if err := secrets.Delete(ctx, secret.Name, metav1.DeleteOptions{}); err != nil {
		t.Fatal(err)
	}
	observe(false, false)
	secret.Labels = nil
	if _, err := secrets.Create(ctx, secret, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	observe(false, false)
	secret.Labels = d.selector(spec.ID)
	secret.StringData[link.InstanceEnv] = "wrong"
	if _, err := secrets.Update(ctx, secret, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	observe(false, false)
	if err := d.ensureSecret(ctx, spec, nil); err != nil {
		t.Fatal(err)
	}
	observe(true, false)
	ns := cs.CoreV1().Namespaces()
	current, err := ns.Get(ctx, "guests", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	current.UID = "second"
	if _, err := ns.Update(ctx, current, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	observe(false, true)
	if _, err := d.Status(ctx, spec.ID); err == nil {
		t.Fatal("observed the wrong namespace")
	}
	if _, err := d.ReinstallID(ctx, spec.ID); err == nil {
		t.Fatal("checked replacement in the wrong namespace")
	}
	if err := d.Reinstall(ctx, spec, false); err == nil {
		t.Fatal("reinstalled in the wrong namespace")
	}
	for _, resource := range []string{"secrets", "deployments"} {
		cs.PrependReactor("get", resource, func(ktesting.Action) (bool, runtime.Object, error) { return true, nil, errors.New("unavailable") })
		observe(false, true)
	}
}

func TestCancellationIdentifiesCommittedCreate(t *testing.T) {
	d, cs, spec := boundGateway(t)
	ctx := t.Context()
	if found, err := d.CreateCommitted(ctx, spec); err != nil || found {
		t.Fatal("premature commit", err)
	}
	if _, err := d.Create(ctx, spec); err != nil {
		t.Fatal(err)
	}
	if found, err := d.CreateCommitted(ctx, spec); err != nil || !found {
		t.Fatal("missed unready deployment", err)
	}
	other := spec
	other.CreateID = "another"
	if found, err := d.CreateCommitted(ctx, other); err == nil || found {
		t.Fatal("accepted foreign creation")
	}
	if _, err := d.Create(ctx, other); !apierrors.IsAlreadyExists(err) || errors.Is(err, driver.ErrCreateUncertain) {
		t.Fatal("treated rejected operation as ambiguous", err)
	}
	cs.PrependReactor("get", "deployments", func(ktesting.Action) (bool, runtime.Object, error) { return true, nil, errors.New("unavailable") })
	if found, err := d.CreateCommitted(ctx, spec); err == nil || found {
		t.Fatal("accepted failed lookup")
	}
	cs.PrependReactor("create", "deployments", func(ktesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewTimeoutError("slow commit", 1)
	})
	if _, err := d.Create(ctx, other); !errors.Is(err, driver.ErrCreateUncertain) {
		t.Fatal("lost ambiguous creation", err)
	}
}

type runnerResources struct {
	dep    *appsv1.Deployment
	secret *corev1.Secret
	pvc    *corev1.PersistentVolumeClaim
	pod    *corev1.Pod
}

func createRunnerResources(t *testing.T) (*Driver, driver.Spec, runnerResources) {
	t.Helper()
	d, _, spec := boundGateway(t)
	if _, err := d.Create(t.Context(), spec); err != nil {
		t.Fatal(err)
	}
	objects, err := d.replacementObjects(t.Context(), spec.ID)
	if err != nil {
		t.Fatal(err)
	}
	dep := objects[""].(*appsv1.Deployment)
	dep.UID, dep.Generation = "deployment", 3
	dep.Status = appsv1.DeploymentStatus{ObservedGeneration: 3, Replicas: 1, UpdatedReplicas: 1, ReadyReplicas: 1}
	secret := objects[secretResource].(*corev1.Secret)
	secret.UID = "secret"
	pvc := objects[volumeResource].(*corev1.PersistentVolumeClaim)
	pvc.UID, pvc.Spec.VolumeName, pvc.Status.Phase = "pvc", "disk", corev1.ClaimBound
	pvc.Status.Capacity = pvc.Spec.Resources.Requests.DeepCopy()
	template := dep.Spec.Template.DeepCopy()
	pod := &corev1.Pod{
		ObjectMeta: template.ObjectMeta,
		Spec:       template.Spec,
		Status:     corev1.PodStatus{Phase: corev1.PodRunning, Conditions: []corev1.PodCondition{{Type: corev1.PodReady, Status: corev1.ConditionTrue}}},
	}
	pod.Name, pod.Namespace, pod.UID = "active", dep.Namespace, "pod"
	spec.CreateID = "" // The allocation has settled.
	return d, spec, runnerResources{dep, secret, pvc, pod}
}

func TestVerifyRunnerValidatesLiveResources(t *testing.T) {
	now := metav1.Now()
	for _, tc := range []struct {
		name   string
		change func(runnerResources)
	}{
		{"unidentified volume", func(r runnerResources) { r.pvc.UID = "" }},
		{"unobserved", func(r runnerResources) { r.dep.Status.ObservedGeneration-- }},
		{"unready", func(r runnerResources) { r.dep.Status.ReadyReplicas = 0 }},
		{"scaling", func(r runnerResources) { r.dep.Status.Replicas++ }},
		{"old template", func(r runnerResources) { r.dep.Spec.Template.Spec.Containers[0].Env[0].Value = "old" }},
		{"old launch", func(r runnerResources) { r.secret.StringData[link.GenerationEnv] = "old" }},
		{"old allocation", func(r runnerResources) { r.pod.Spec.Containers[0].Env[0].Value = "old" }},
		{"missing pin", func(r runnerResources) { r.pod.Spec.Containers[0].Env = r.pod.Spec.Containers[0].Env[1:] }},
		{"injected pin", func(r runnerResources) {
			c := &r.pod.Spec.Containers[0]
			c.Env = append(c.Env, corev1.EnvVar{Name: "GRASP_BOOT_ALLOCATION", Value: "old"})
		}},
		{"override", func(r runnerResources) {
			c := &r.pod.Spec.Containers[0]
			c.Env = append(c.Env, corev1.EnvVar{Name: link.RunnerKeyEnv, Value: "other"})
		}},
		{"other workspace", func(r runnerResources) { r.pod.Spec.Containers[0].Env[1].Value = "/other" }},
		{"read only", func(r runnerResources) { r.pod.Spec.Containers[0].VolumeMounts[0].ReadOnly = true }},
		{"missing source", func(r runnerResources) { r.pod.Spec.Containers[0].VolumeMounts[1].SubPath = "cache" }},
		{"remount", func(r runnerResources) { r.pod.Spec.Containers[0].VolumeMounts[0].SubPath = "cache" }},
		{"other disk", func(r runnerResources) { r.pod.Spec.Volumes[0].PersistentVolumeClaim.ClaimName = "other" }},
		{"unconfirmed capacity", func(r runnerResources) { r.pvc.Status.Capacity = nil }},
		{"different limits", func(r runnerResources) { r.pod.Spec.Containers[0].Resources.Limits = nil }},
		{"pending claim", func(r runnerResources) { r.pvc.Status.Phase = corev1.ClaimPending }},
		{"read only claim", func(r runnerResources) {
			r.pvc.Spec.AccessModes = []corev1.PersistentVolumeAccessMode{corev1.ReadOnlyMany}
		}},
		{"unowned claim", func(r runnerResources) { r.pvc.Labels = nil }},
		{"deleting claim", func(r runnerResources) { r.pvc.DeletionTimestamp = &now }},
		{"terminating", func(r runnerResources) { r.pod.DeletionTimestamp = &now }},
		{"unknown phase", func(r runnerResources) { r.pod.Status.Phase = corev1.PodUnknown }},
		{"unknown readiness", func(r runnerResources) { r.pod.Status.Conditions[0].Status = corev1.ConditionUnknown }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, spec, r := createRunnerResources(t)
			tc.change(r)
			d.cs = fake.NewSimpleClientset(r.dep, r.secret, r.pvc, r.pod, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "guests", UID: "first"}})
			if d.VerifyRunner(t.Context(), spec) || d.VerifyRunnerCommand(t.Context(), spec) {
				t.Fatal("admitted uncertain writer")
			}
		})
	}
}

func TestRunnerInventoryScope(t *testing.T) {
	d, spec, r := createRunnerResources(t)
	ns := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "guests", UID: "first"}}
	client := fake.NewSimpleClientset(ns, r.dep, r.secret, r.pvc, r.pod)
	d.cs = client
	ctx := t.Context()
	list := d.WithRunnerInventory(ctx)
	if len(client.Actions()) != 0 {
		t.Fatal("inventory queried the provider before route selection")
	}
	for range 2 {
		if !d.VerifyRunner(list, spec) {
			t.Fatal("valid allocation unavailable")
		}
	}
	counts := map[string]int{}
	for _, a := range client.Actions() {
		counts[a.GetResource().Resource]++
	}
	if counts["pods"] != 1 || counts["namespaces"] != 1 || counts["secrets"] != 2 {
		t.Fatalf("inventory reads: %v", counts)
	}
	other := r.pod.DeepCopy()
	other.Name, other.UID, other.Labels = "unlabelled", "other", nil
	if _, err := client.CoreV1().Pods(other.Namespace).Create(ctx, other, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	if d.VerifyRunner(ctx, spec) || d.VerifyRunner(d.WithRunnerInventory(ctx), spec) {
		t.Fatal("reused old observation or missed an unlabelled PVC writer")
	}
}

func TestRunnerCommandChecksOnlyItsAllocation(t *testing.T) {
	d, spec, r := createRunnerResources(t)
	ns := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "guests", UID: "first"}}
	client := fake.NewSimpleClientset(ns, r.dep, r.secret, r.pvc, r.pod)
	d.cs = client
	client.PrependReactor("list", "pods", func(a ktesting.Action) (bool, runtime.Object, error) {
		selector := a.(ktesting.ListAction).GetListRestrictions().Labels
		if id, ok := selector.RequiresExactMatch("sandbox-gateway.io/id"); !ok || id != spec.ID {
			t.Fatal("command listed unrelated Pods")
		}
		return false, nil, nil
	})
	ctx := t.Context()
	if !d.VerifyRunnerCommand(ctx, spec) {
		t.Fatal("ready allocation denied")
	}
	other := r.pod.DeepCopy()
	other.Name, other.UID = "predecessor", "previous"
	if _, err := client.CoreV1().Pods(other.Namespace).Create(ctx, other, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	if d.VerifyRunnerCommand(ctx, spec) {
		t.Fatal("admitted command with two active Pods")
	}
}

func TestVerifyRunnerRequiresOneWriter(t *testing.T) {
	d, spec, r := createRunnerResources(t)
	ns := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "guests", UID: "first"}}
	check := func(want bool, pods ...*corev1.Pod) {
		t.Helper()
		objects := []runtime.Object{ns, r.dep, r.secret, r.pvc}
		for _, p := range pods {
			objects = append(objects, p)
		}
		d.cs = fake.NewSimpleClientset(objects...)
		if d.VerifyRunner(t.Context(), spec) != want {
			t.Fatalf("expected admission=%v", want)
		}
	}
	check(false)
	check(true, r.pod)
	if !d.VerifyRunner(t.Context(), spec) {
		t.Fatal("reconnect rejected")
	}
	other := r.pod.DeepCopy()
	other.Name, other.UID = "other", "other"
	check(false, r.pod, other)
	other.Labels = nil // ReadWriteOnce permits multiple pods on the same node.
	check(false, r.pod, other)
	now := metav1.Now()
	other.DeletionTimestamp = &now
	check(false, r.pod, other)
	other.DeletionTimestamp = nil
	other.Status.Phase = corev1.PodSucceeded
	check(true, r.pod, other)
	other.Status.Phase = corev1.PodRunning
	other.Spec.Volumes = nil
	check(true, r.pod, other)
	client := d.cs.(*fake.Clientset)
	client.PrependReactor("list", "pods", func(ktesting.Action) (bool, runtime.Object, error) {
		return true, nil, errors.New("unavailable")
	})
	if d.VerifyRunner(t.Context(), spec) {
		t.Fatal("admitted after inconclusive Pod listing")
	}
}
