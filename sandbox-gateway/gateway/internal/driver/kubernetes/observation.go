package kubernetes

import (
	"context"
	"errors"
	"slices"
	"time"

	"sandbox-gateway/internal/driver"

	"github.com/cocofhu/grasp/link"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
)

func (d *Driver) owns(obj metav1.Object, id string) bool {
	return obj.GetNamespace() == d.opts.Namespace &&
		labels.SelectorFromSet(d.selector(id)).Matches(labels.Set(obj.GetLabels()))
}

func matchesOperation(annotations map[string]string, spec driver.Spec) bool {
	return (spec.CreateID != "" || spec.ReinstallID != "") &&
		annotations[createAnnotation] == spec.CreateID && annotations[reinstallAnnotation] == spec.ReinstallID
}

func (d *Driver) matchesCreate(dep *appsv1.Deployment, spec driver.Spec) bool {
	template := dep.Spec.Template
	return dep.Name == d.resourceName(spec.ID) && d.owns(dep, spec.ID) &&
		labels.SelectorFromSet(d.selector(spec.ID)).Matches(labels.Set(template.Labels)) &&
		matchesOperation(template.Annotations, spec)
}

// CreateCommitted is a read-only check of the last dispatched write.
func (d *Driver) CreateCommitted(ctx context.Context, spec driver.Spec) (bool, error) {
	obj, err := d.pendingObject(ctx, spec)
	if err != nil || obj == nil {
		return false, err
	}
	// A pre-update Secret with the same UID is safe to cancel, but does
	// not prove that a replacement of its contents has committed.
	return spec.PendingResource == "" || matchesOperation(obj.GetAnnotations(), spec), nil
}

func (d *Driver) readObject(ctx context.Context, id, resource string) (metav1.Object, error) {
	ns := d.opts.Namespace
	var obj metav1.Object
	var err error
	switch resource {
	case secretResource:
		obj, err = d.cs.CoreV1().Secrets(ns).Get(ctx, d.secretName(id), metav1.GetOptions{})
	case volumeResource:
		obj, err = d.cs.CoreV1().PersistentVolumeClaims(ns).Get(ctx, d.pvcName(id), metav1.GetOptions{})
	case "":
		obj, err = d.cs.AppsV1().Deployments(ns).Get(ctx, d.resourceName(id), metav1.GetOptions{})
	default:
		return nil, errors.New("unknown pending Kubernetes resource")
	}
	if apierrors.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return obj, nil
}

// Return the exact object that passed the operation check. Cancellation uses
// its UID and resourceVersion directly, without a second lookup by name.
func (d *Driver) pendingObject(ctx context.Context, spec driver.Spec) (metav1.Object, error) {
	obj, err := d.readObject(ctx, spec.ID, spec.PendingResource)
	if err != nil || obj == nil {
		return nil, err
	}
	if dep, ok := obj.(*appsv1.Deployment); ok {
		if !d.matchesCreate(dep, spec) {
			return nil, errors.New("deployment does not match pending creation")
		}
	} else {
		// A timed-out conditional update may still show the pre-update
		// annotations. Its original UID is sufficient to fence that case.
		matched := matchesOperation(obj.GetAnnotations(), spec)
		if spec.PendingUID != "" {
			matched = string(obj.GetUID()) == spec.PendingUID
		}
		if !d.owns(obj, spec.ID) || !matched {
			return nil, errors.New("resource does not match pending allocation")
		}
	}
	if err := d.checkBoundNamespace(ctx); err != nil {
		return nil, err
	}
	return obj, nil
}

// ObserveCreate confirms a delayed allocation, never creating or relabeling
// resources. A ready replica alone cannot establish the Runtime binding.
func (d *Driver) ObserveCreate(ctx context.Context, spec driver.Spec) (*driver.Handle, error) {
	ns, id := d.opts.Namespace, spec.ID
	dep, err := d.cs.AppsV1().Deployments(ns).Get(ctx, d.resourceName(id), metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if deploymentStatus(dep) != driver.StatusRunning || dep.Status.ObservedGeneration < dep.Generation {
		return nil, nil
	}
	valid, err := d.matchesBinding(ctx, spec, dep)
	if err != nil || !valid {
		return nil, err
	}
	return &driver.Handle{ID: id, Name: dep.Name, Namespace: ns, Status: driver.StatusRunning}, nil
}

func (d *Driver) matchesBinding(ctx context.Context, spec driver.Spec, dep *appsv1.Deployment) (bool, error) {
	ns, id := d.opts.Namespace, spec.ID
	if !d.matchesCreate(dep, spec) || dep.DeletionTimestamp != nil ||
		!usesRuntimeSecret(dep.Spec.Template.Spec.Containers, d.secretName(id), spec.Image) {
		return false, nil
	}
	secret, err := d.cs.CoreV1().Secrets(ns).Get(ctx, d.secretName(id), metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if secret.DeletionTimestamp != nil || !d.owns(secret, id) {
		return false, nil
	}
	for _, key := range runtimeKeys {
		value, ok := secret.StringData[key]
		if !ok {
			value = string(secret.Data[key])
		}
		if value != spec.Env[key] {
			return false, nil
		}
	}
	return true, d.checkBoundNamespace(ctx)
}

// PrepareColdRepair fences an explicit retry to the failed rollout. A later
// readiness update changes resourceVersion and invalidates the removal.
func (d *Driver) PrepareColdRepair(ctx context.Context, spec driver.Spec) (func(context.Context) error, error) {
	ns, id := d.opts.Namespace, spec.ID
	deps := d.cs.AppsV1().Deployments(ns)
	dep, err := deps.Get(ctx, d.resourceName(id), metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	valid, err := d.matchesBinding(ctx, spec, dep)
	if err != nil {
		return nil, err
	}
	if valid && deploymentStatus(dep) == driver.StatusRunning && dep.Status.ObservedGeneration >= dep.Generation {
		return nil, driver.ErrColdReady
	}
	if !valid || dep.Status.ReadyReplicas != 0 {
		return nil, errors.New("cold restore no longer matches an unready workload")
	}
	pvc, err := d.cs.CoreV1().PersistentVolumeClaims(ns).Get(ctx, d.pvcName(id), metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	if pvc.DeletionTimestamp != nil || !d.owns(pvc, id) {
		return nil, errors.New("cold restore volume does not match the workload")
	}
	return func(ctx context.Context) error {
		if err := d.checkBoundNamespace(ctx); err != nil {
			return err
		}
		fg := metav1.DeletePropagationForeground
		opts := metav1.DeleteOptions{PropagationPolicy: &fg, Preconditions: &metav1.Preconditions{UID: &dep.UID, ResourceVersion: &dep.ResourceVersion}}
		if err := deps.Delete(ctx, dep.Name, opts); err != nil {
			return err
		}
		return d.waitDeploymentGone(ctx, dep.Name, 2*time.Minute)
	}, nil
}

var runtimeKeys = []string{link.RuntimeKeyEnv, link.RuntimeInstanceEnv, link.RuntimeServersEnv, link.PoolEnv, link.RuntimeCAEnv}

func usesRuntimeSecret(containers []corev1.Container, name, image string) bool {
	for _, c := range containers {
		if c.Name != sandboxContainer {
			continue
		}
		if c.Image != image || len(c.EnvFrom) != 1 || c.EnvFrom[0].Prefix != "" || c.EnvFrom[0].SecretRef == nil || c.EnvFrom[0].SecretRef.Name != name {
			return false
		}
		// Explicit env takes precedence over envFrom.
		for _, v := range c.Env {
			if slices.Contains(runtimeKeys, v.Name) {
				return false
			}
		}
		return true
	}
	return false
}
