package kubernetes

import (
	"context"
	"fmt"
	"slices"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// observedStopped requires controller convergence and actual process exit.
// Spec.replicas=0 is only intent: a terminating Pod can still run user code.
func (d *Driver) observedStopped(ctx context.Context, id string, dep *appsv1.Deployment) (bool, error) {
	if dep.Spec.Replicas == nil || *dep.Spec.Replicas != 0 || dep.Status.ObservedGeneration < dep.Generation || dep.Status.Replicas != 0 || dep.Status.ReadyReplicas != 0 {
		return false, nil
	}
	pods, err := d.activeWorkspacePods(ctx, id, "")
	return err == nil && len(pods) == 0, err
}

// ReadWriteOnce still allows multiple Pods on one node. A second holder
// can reference this claim without the labels of the managed Deployment.
func (d *Driver) activeWorkspacePods(ctx context.Context, id, selector string) ([]*corev1.Pod, error) {
	var pods *corev1.PodList
	var err error
	if list, ok := ctx.Value(runnerInventoryKey{}).(runnerInventory); ok && selector == "" {
		pods, err = list.pods()
	} else {
		pods, err = d.cs.CoreV1().Pods(d.opts.Namespace).List(ctx, metav1.ListOptions{LabelSelector: selector})
	}
	if err != nil {
		return nil, err
	}
	var active []*corev1.Pod
	claim := d.pvcName(id)
	for i := range pods.Items {
		pod := &pods.Items[i]
		if pod.DeletionTimestamp == nil && (pod.Status.Phase == corev1.PodSucceeded || pod.Status.Phase == corev1.PodFailed) {
			continue
		}
		if d.owns(pod, id) || slices.ContainsFunc(pod.Spec.Volumes, func(v corev1.Volume) bool {
			return v.PersistentVolumeClaim != nil && v.PersistentVolumeClaim.ClaimName == claim
		}) {
			active = append(active, pod)
		}
	}
	return active, nil
}

func (d *Driver) waitStopped(ctx context.Context, id string) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	for {
		dep, err := d.cs.AppsV1().Deployments(d.opts.Namespace).Get(ctx, d.resourceName(id), metav1.GetOptions{})
		if err != nil {
			return err
		}
		if dep.Spec.Replicas == nil || *dep.Spec.Replicas != 0 {
			return fmt.Errorf("sandbox %s stop was superseded by a start request", id)
		}
		stopped, err := d.observedStopped(ctx, id, dep)
		if err != nil {
			return err
		}
		if stopped {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("sandbox %s process exit has not been confirmed: %w", id, ctx.Err())
		case <-ticker.C:
		}
	}
}
