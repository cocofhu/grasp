package kubernetes

import (
	"context"
	"errors"
	"slices"

	"sandbox-gateway/internal/driver"

	"github.com/cocofhu/grasp/link"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
)

func (d *Driver) matchesCreate(dep *appsv1.Deployment, spec driver.Spec) bool {
	owner := labels.SelectorFromSet(d.selector(spec.ID))
	template := dep.Spec.Template
	return spec.CreateID != "" && dep.Namespace == d.opts.Namespace && owner.Matches(labels.Set(dep.Labels)) &&
		owner.Matches(labels.Set(template.Labels)) && template.Annotations[createAnnotation] == spec.CreateID &&
		template.Annotations[reinstallAnnotation] == ""
}

// CreateCommitted distinguishes an absent workload from the matching late
// creation. Cancellation must never target a foreign generation.
func (d *Driver) CreateCommitted(ctx context.Context, spec driver.Spec) (bool, error) {
	dep, err := d.cs.AppsV1().Deployments(d.opts.Namespace).Get(ctx, d.resourceName(spec.ID), metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !d.matchesCreate(dep, spec) {
		return false, errors.New("deployment does not match pending creation")
	}
	return true, d.checkBoundNamespace(ctx)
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
	owner := labels.SelectorFromSet(d.selector(id))
	template := dep.Spec.Template
	if !d.matchesCreate(dep, spec) || dep.DeletionTimestamp != nil ||
		deploymentStatus(dep) != driver.StatusRunning || dep.Status.ObservedGeneration < dep.Generation ||
		!usesRuntimeSecret(template.Spec.Containers, d.secretName(id), spec.Image) {
		return nil, nil
	}
	secret, err := d.cs.CoreV1().Secrets(ns).Get(ctx, d.secretName(id), metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if secret.Namespace != ns || secret.DeletionTimestamp != nil || !owner.Matches(labels.Set(secret.Labels)) {
		return nil, nil
	}
	for _, key := range runtimeKeys {
		value, ok := secret.StringData[key]
		if !ok {
			value = string(secret.Data[key])
		}
		if value != spec.Env[key] {
			return nil, nil
		}
	}
	if err := d.checkBoundNamespace(ctx); err != nil {
		return nil, err
	}
	return &driver.Handle{ID: id, Name: dep.Name, Namespace: ns, Status: driver.StatusRunning}, nil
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
