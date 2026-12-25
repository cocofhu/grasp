package kubernetes

import (
	"context"
	"errors"
	"fmt"

	"sandbox-gateway/internal/driver"

	appsv1 "k8s.io/api/apps/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
)

const removingOriginal = "removing-original"

func identity(obj metav1.Object) driver.ResourceIdentity {
	annotations := obj.GetAnnotations()
	if dep, ok := obj.(*appsv1.Deployment); ok {
		annotations = dep.Spec.Template.Annotations
	}
	return driver.ResourceIdentity{UID: string(obj.GetUID()), CreateID: annotations[createAnnotation], ReinstallID: annotations[reinstallAnnotation]}
}

func originalResource(spec driver.Spec, resource string, obj metav1.Object) bool {
	if spec.Previous == nil {
		return true
	}
	previous, ok := spec.Previous.Resources[resource]
	return ok && previous == identity(obj)
}

// Capture every named object before mutating any of them. The same reads
// supply the resourceVersions for conditional deletes. Never persist data
// from the Secret or a whole Kubernetes object in the replacement journal.
func (d *Driver) replacementObjects(ctx context.Context, id string) (checkedObjects, error) {
	objects := checkedObjects{}
	for _, resource := range []string{"", secretResource, volumeResource} {
		obj, err := d.readObject(ctx, id, resource)
		if err != nil {
			return nil, err
		}
		if obj != nil {
			if !d.owns(obj, id) {
				return nil, errors.New("replacement resource belongs to another installation")
			}
			if dep, ok := obj.(*appsv1.Deployment); ok && !labels.SelectorFromSet(d.selector(id)).Matches(labels.Set(dep.Spec.Template.Labels)) {
				return nil, errors.New("replacement pod template belongs to another sandbox")
			}
		}
		objects[resource] = obj
	}
	return objects, d.checkBoundNamespace(ctx)
}

func (d *Driver) ReinstallTracked(ctx context.Context, spec driver.Spec, keep bool, checkpoint func(driver.Spec) error) error {
	objects, err := d.replacementObjects(ctx, spec.ID)
	if err != nil {
		return err
	}
	spec.Previous = &driver.ReplacementInventory{Resources: make(map[string]driver.ResourceIdentity)}
	for resource, obj := range objects {
		if obj != nil {
			spec.Previous.Resources[resource] = identity(obj)
		}
	}
	return d.reinstall(ctx, spec, keep, objects, checkpoint)
}

func (d *Driver) reinstall(ctx context.Context, spec driver.Spec, keep bool, objects checkedObjects, checkpoint func(driver.Spec) error) error {
	if err := d.checkBoundNamespace(ctx); err != nil {
		return err
	}
	before := func(resource string) error {
		if checkpoint == nil {
			return nil
		}
		spec.PendingResource = resource
		return checkpoint(spec)
	}
	if err := before(removingOriginal); err != nil {
		return err
	}
	if err := d.deleteDeployment(ctx, spec.ID, objects); err != nil {
		return fmt.Errorf("delete deployment: %w", err)
	}
	if !keep {
		if err := d.deletePVC(ctx, spec.ID, objects); err != nil {
			return fmt.Errorf("delete pvc: %w", err)
		}
	}
	if err := before(secretResource); err != nil {
		return err
	}
	if err := d.ensureSecret(ctx, spec); err != nil {
		return err
	}
	res := d.resolveResources(spec.Resources)
	if err := before(volumeResource); err != nil {
		return err
	}
	if err := d.ensurePVC(ctx, spec, res.DiskGi); err != nil {
		return err
	}
	if err := before(""); err != nil {
		return err
	}
	return d.ensureDeployment(ctx, spec, res)
}

// An original object can be removed on explicit cancellation, but its
// presence cannot confirm a later POST. A conditional update is different:
// deleting its exact UID also precludes a delayed update of that object.
func (d *Driver) replacementCleanup(ctx context.Context, spec driver.Spec) (checkedObjects, bool, error) {
	objects, err := d.replacementObjects(ctx, spec.ID)
	if err != nil {
		return nil, false, err
	}
	confirmed := spec.PendingResource == removingOriginal
	for resource, obj := range objects {
		if obj == nil {
			continue
		}
		original := originalResource(spec, resource, obj)
		current := identity(obj)
		replacement := spec.ReinstallID != "" && current.ReinstallID == spec.ReinstallID && current.CreateID == ""
		if !original && !replacement {
			return nil, false, errors.New("resource does not match original or replacement")
		}
		if resource == spec.PendingResource {
			if spec.PendingUID != "" {
				if current.UID != spec.PendingUID {
					return nil, false, errors.New("replacement update target changed")
				}
				confirmed = true
			} else {
				confirmed = replacement
			}
		}
	}
	return objects, confirmed, nil
}
