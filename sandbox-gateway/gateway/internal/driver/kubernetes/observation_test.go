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
