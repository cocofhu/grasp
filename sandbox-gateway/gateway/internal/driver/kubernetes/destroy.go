package kubernetes

import (
	"context"
	"errors"
	"fmt"
	"time"

	"sandbox-gateway/internal/driver"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
)

// Destroy confirms removal, including finalizers, before returning the capacity
// slot. A successful DELETE response alone only acknowledges deletion intent.
func (d *Driver) Destroy(ctx context.Context, id string) error {
	return d.destroy(ctx, id, nil, true)
}

type checkedObjects map[string]metav1.Object

func (d *Driver) DestroyPending(ctx context.Context, spec driver.Spec) (bool, error) {
	return d.DestroyPendingTracked(ctx, spec, nil)
}

// Save confirmation before deleting anything. If a later PVC or Secret
// operation fails, another owner can resume without waiting for a write
// whose only evidence was the resource we just deleted.
func (d *Driver) DestroyPendingTracked(ctx context.Context, spec driver.Spec, checkpoint func(driver.Spec) error) (bool, error) {
	confirmed := spec.DeleteConfirmed
	var writes checkedObjects
	var changed, settled bool
	archived := spec.Previous != nil && spec.Previous.Completed == nil && spec.CreateID == "" && spec.ReinstallID == ""
	if spec.Previous != nil {
		count := len(spec.Previous.Earlier)
		var err error
		writes, err = d.replacementCleanup(ctx, &spec)
		if err != nil {
			return false, err
		}
		changed = count != len(spec.Previous.Earlier)
		// Only use this result after destroy succeeds. An update with a UID
		// precondition cannot race a successful removal to recreate its target.
		current := archived || spec.DeleteConfirmed || spec.PendingUID != "" ||
			spec.PendingResource == removingOriginal || spec.Previous.Completed != nil
		settled = current && len(spec.Previous.EarlierCreates()) == 0
	} else {
		obj, err := d.pendingObject(ctx, spec)
		if err != nil {
			return false, err
		}
		spec.DeleteConfirmed = spec.DeleteConfirmed || obj != nil || spec.PendingUID != ""
		settled = spec.DeleteConfirmed
		writes = checkedObjects{spec.PendingResource: obj}
	}
	if checkpoint != nil && (changed || confirmed != spec.DeleteConfirmed) {
		if err := checkpoint(spec); err != nil {
			return false, err
		}
	}
	// A stopped allocation has no active Pod set. Only remove verified
	// late objects, using foreground deletion for a late Deployment.
	return settled, d.destroy(ctx, spec.ID, writes, !archived)
}

// Reuse the checked version or its absence for the dispatched step. Earlier
// resources still need their own ownership checks before removal.
func (w checkedObjects) lookup(resource string, get func() (metav1.Object, error)) (metav1.Object, error) {
	if obj, ok := w[resource]; ok {
		return obj, nil
	}
	return get()
}

func (d *Driver) destroy(ctx context.Context, id string, write checkedObjects, removePods bool) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	if err := d.deleteDeployment(ctx, id, write); err != nil {
		return fmt.Errorf("delete deployment: %w", err)
	}
	if removePods {
		if err := d.deleteRemainingPods(ctx, id); err != nil {
			return fmt.Errorf("delete sandbox pods: %w", err)
		}
	}
	var errs []error
	if err := d.deletePVC(ctx, id, write); err != nil {
		errs = append(errs, fmt.Errorf("delete pvc: %w", err))
	}
	if err := d.deleteSecret(ctx, id, write); err != nil {
		errs = append(errs, fmt.Errorf("delete secret: %w", err))
	}
	return errors.Join(errs...)
}

// Inventory may be stale. Verify the installation and pin the delete to
// the observed object so a name reused in another namespace is not enough.
func (d *Driver) deletionOptions(ctx context.Context, id string, obj metav1.Object) (metav1.DeleteOptions, error) {
	if !d.owns(obj, id) {
		return metav1.DeleteOptions{}, errors.New("resource does not belong to this sandbox installation")
	}
	uid, version := obj.GetUID(), obj.GetResourceVersion()
	return metav1.DeleteOptions{Preconditions: &metav1.Preconditions{UID: &uid, ResourceVersion: &version}}, d.checkBoundNamespace(ctx)
}

func (d *Driver) deleteSecret(ctx context.Context, id string, write checkedObjects) error {
	secrets := d.cs.CoreV1().Secrets(d.opts.Namespace)
	name := d.secretName(id)
	secret, err := write.lookup(secretResource, func() (metav1.Object, error) {
		return secrets.Get(ctx, name, metav1.GetOptions{})
	})
	if err != nil || secret == nil {
		return ignoreNotFound(err)
	}
	opts, err := d.deletionOptions(ctx, id, secret)
	if err != nil {
		return err
	}
	if err := ignoreNotFound(secrets.Delete(ctx, name, opts)); err != nil {
		return err
	}
	return waitDeleted(ctx, func() error {
		_, err := secrets.Get(ctx, name, metav1.GetOptions{})
		return err
	})
}

func (d *Driver) deleteRemainingPods(ctx context.Context, id string) error {
	for {
		pods, err := d.cs.CoreV1().Pods(d.opts.Namespace).List(ctx, metav1.ListOptions{LabelSelector: labels.Set(d.selector(id)).String()})
		if err != nil {
			return err
		}
		if len(pods.Items) == 0 {
			return nil
		}
		for _, pod := range pods.Items {
			uid := pod.UID
			opts := metav1.DeleteOptions{Preconditions: &metav1.Preconditions{UID: &uid}}
			if err := ignoreNotFound(d.cs.CoreV1().Pods(d.opts.Namespace).Delete(ctx, pod.Name, opts)); err != nil {
				return err
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}

func waitDeleted(ctx context.Context, get func() error) error {
	for {
		err := get()
		if apierrors.IsNotFound(err) {
			return nil
		}
		if err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}
