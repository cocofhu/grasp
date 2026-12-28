package kubernetes

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"

	"sandbox-gateway/internal/driver"

	appsv1 "k8s.io/api/apps/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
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

// Earlier writes are scoped to both the operation and the resource kind.
// Seeing a Secret from a previous attempt cannot settle its Deployment POST.
func matchesEarlier(w driver.InFlightWrite, obj metav1.Object) bool {
	if obj == nil {
		return false
	}
	return sameWrite(w.ResourceIdentity, identity(obj))
}

func sameWrite(w, actual driver.ResourceIdentity) bool {
	return (w.UID == "" || actual.UID == w.UID) &&
		(w.CreateID != "" || w.ReinstallID != "") &&
		actual.CreateID == w.CreateID && actual.ReinstallID == w.ReinstallID
}

// A retry must not turn an unrelated object into an original by taking a
// new inventory. The last request also identifies earlier successful steps
// of that rollout, such as its Secret before a timed-out Deployment.
func knownBeforeRetry(spec driver.Spec, resource string, obj metav1.Object) bool {
	if originalResource(spec, resource, obj) {
		return true
	}
	inventory := spec.Previous
	current := identity(obj)
	if spec.CreateID != "" && sameWrite(driver.ResourceIdentity{CreateID: spec.CreateID}, current) {
		return true
	}
	if inventory.Completed != nil && sameWrite(*inventory.Completed, current) {
		return true
	}
	for _, w := range inventory.Earlier {
		if w.Resource == resource && matchesEarlier(w, obj) {
			return true
		}
	}
	if len(inventory.Earlier) == 0 || inventory.Completed != nil {
		return false
	}
	last := inventory.Earlier[len(inventory.Earlier)-1]
	prerequisite := (last.Resource == volumeResource && resource == secretResource) ||
		(last.Resource == "" && resource != "")
	// The update UID applies only to the last step itself.
	last.UID = ""
	return prerequisite && matchesEarlier(last, obj)
}

// Move a confirmed request into the inventory, pinning its UID before a
// later delete can make it disappear. Never mutate a previous checkpoint.
func observeEarlier(previous *driver.ReplacementInventory, objects checkedObjects) *driver.ReplacementInventory {
	next := &driver.ReplacementInventory{Resources: make(map[string]driver.ResourceIdentity), Completed: previous.Completed}
	maps.Copy(next.Resources, previous.Resources)
	for _, w := range previous.Earlier {
		if w.Resource == removingOriginal {
			continue
		}
		if obj := objects[w.Resource]; matchesEarlier(w, obj) {
			next.Resources[w.Resource] = identity(obj)
		} else if w.UID != "" && (obj == nil || string(obj.GetUID()) != w.UID) {
			// A conditional update cannot recreate its deleted target.
			continue
		} else {
			next.Earlier = append(next.Earlier, w)
		}
	}
	return next
}

func nextInventory(spec driver.Spec, objects checkedObjects) (*driver.ReplacementInventory, error) {
	inventory := &driver.ReplacementInventory{Resources: make(map[string]driver.ResourceIdentity)}
	if spec.Previous != nil {
		inventory.Earlier = spec.Previous.Earlier
	}
	for resource, obj := range objects {
		if obj != nil {
			if !knownBeforeRetry(spec, resource, obj) {
				return nil, errors.New("resource does not match any previous allocation")
			}
			inventory.Resources[resource] = identity(obj)
		}
	}
	return observeEarlier(inventory, objects), nil
}

func (d *Driver) RestoreInventory(ctx context.Context, spec driver.Spec) (*driver.ReplacementInventory, error) {
	objects, err := d.replacementObjects(ctx, spec.ID)
	if err != nil {
		return nil, err
	}
	if objects[""] != nil {
		return nil, errors.New("deployment appeared before cold restore")
	}
	if spec.CreateID == "" {
		return nextInventory(spec, objects)
	}
	return d.coldInventory(spec, objects)
}

func (d *Driver) ReinstallTracked(ctx context.Context, spec driver.Spec, keep bool, checkpoint func(driver.Spec) error) error {
	objects, err := d.replacementObjects(ctx, spec.ID)
	if err != nil {
		return err
	}
	spec.Previous, err = nextInventory(spec, objects)
	if err != nil {
		return err
	}
	return d.reinstall(ctx, spec, keep, objects, checkpoint)
}

func (d *Driver) reinstall(ctx context.Context, spec driver.Spec, keep bool, objects checkedObjects, checkpoint func(driver.Spec) error) error {
	if err := d.checkBoundNamespace(ctx); err != nil {
		return err
	}
	var checkpointErr error
	before := func(resource, uid string) error {
		if checkpoint == nil {
			return nil
		}
		spec.PendingResource, spec.PendingUID = resource, uid
		checkpointErr = checkpoint(spec)
		return checkpointErr
	}
	if err := before(removingOriginal, ""); err != nil {
		return err
	}
	if spec.Previous != nil && len(spec.Previous.Earlier) != 0 {
		// The earlier write may have committed while this checkpoint was
		// being saved. Only the expected generation may join the inventory.
		fresh, err := d.replacementObjects(ctx, spec.ID)
		if err != nil {
			return err
		}
		updated := observeEarlier(spec.Previous, fresh)
		changed := len(updated.Earlier) != len(spec.Previous.Earlier)
		spec.Previous = updated
		for resource, obj := range fresh {
			if obj != nil && !originalResource(spec, resource, obj) {
				return errors.New("resource changed during replacement handoff")
			}
		}
		if changed {
			if err := before(removingOriginal, ""); err != nil {
				return err
			}
		}
		objects = fresh
	}
	if err := d.deleteDeployment(ctx, spec.ID, objects); err != nil {
		return fmt.Errorf("delete deployment: %w", err)
	}
	if !keep {
		if err := d.deletePVC(ctx, spec.ID, objects); err != nil {
			return fmt.Errorf("delete pvc: %w", err)
		}
	}
	resource, err := d.writeReplacement(ctx, &spec, before)
	// A failed checkpoint leaves the previous step authoritative. It is
	// not a provider rejection and must not settle the replacement.
	if checkpointErr != nil || err == nil || errors.Is(err, driver.ErrCreateUncertain) {
		return err
	}
	rejection := &driver.ReplacementRejection{Resource: resource, Cause: err}
	var apiStatus apierrors.APIStatus
	if errors.As(err, &apiStatus) {
		status := apiStatus.Status()
		if status.Code >= http.StatusBadRequest && status.Code < http.StatusInternalServerError {
			rejection.Code = status.Code
			rejection.Reason = rejectionReason(status)
		}
	}
	return rejection
}

// A provider can echo submitted values in any free-form status field,
// including Reason. Never copy messages, object names or field causes.
func rejectionReason(status metav1.Status) string {
	switch status.Reason {
	case metav1.StatusReasonForbidden:
		// ResourceQuota reports Forbidden. Recognize its admission prefix
		// without copying quota names, requested quantities or limits.
		message := status.Message
		if _, detail, ok := strings.Cut(message, " is forbidden: "); ok {
			message = detail
		}
		prefix, _, _ := strings.Cut(message, ":")
		if status.Code == http.StatusForbidden && (prefix == "exceeded quota" || prefix == "quota exceeded") {
			return "Forbidden, quota exceeded"
		}
		return string(metav1.StatusReasonForbidden)
	case metav1.StatusReasonBadRequest, metav1.StatusReasonUnauthorized, metav1.StatusReasonNotFound,
		metav1.StatusReasonAlreadyExists, metav1.StatusReasonConflict, metav1.StatusReasonInvalid,
		metav1.StatusReasonTooManyRequests, metav1.StatusReasonRequestEntityTooLarge:
		return string(status.Reason)
	default:
		return ""
	}
}

// Identify the resource by the attempted operation, never by provider
// metadata or the previous checkpoint (which may refer to another step).
func (d *Driver) writeReplacement(ctx context.Context, spec *driver.Spec, before writeCheckpoint) (string, error) {
	if err := d.ensureSecret(ctx, *spec, before); err != nil {
		return "Secret", err
	}
	if spec.Previous != nil && len(spec.Previous.Earlier) != 0 {
		// The successful write has advanced the version or created a new
		// UID. Old conditional updates can no longer take effect. An earlier
		// POST, however, can still commit when the name becomes free.
		next := *spec.Previous
		next.Earlier = slices.DeleteFunc(slices.Clone(next.Earlier), func(w driver.InFlightWrite) bool {
			return w.Resource == secretResource && w.UID != ""
		})
		spec.Previous = &next
	}
	res := d.resolveResources(spec.Resources)
	if err := d.ensurePVC(ctx, *spec, res.DiskGi, before); err != nil {
		return "PersistentVolumeClaim", err
	}
	if err := before("", ""); err != nil {
		return "", err
	}
	return "Deployment", d.ensureDeployment(ctx, *spec, res)
}

// An original object can be removed on explicit cancellation, but its
// presence cannot confirm a later POST. A conditional update is different:
// deleting its exact UID also precludes a delayed update of that object.
func (d *Driver) replacementCleanup(ctx context.Context, spec *driver.Spec) (checkedObjects, error) {
	objects, err := d.replacementObjects(ctx, spec.ID)
	if err != nil {
		return nil, err
	}
	spec.Previous = observeEarlier(spec.Previous, objects)
	active := driver.ResourceIdentity{CreateID: spec.CreateID, ReinstallID: spec.ReinstallID}
	if spec.Previous.Completed != nil {
		active = *spec.Previous.Completed
	}
	for resource, obj := range objects {
		if obj == nil {
			continue
		}
		current := identity(obj)
		replacement := sameWrite(active, current)
		pinned, recorded := spec.Previous.Resources[resource]
		if !(recorded && current == pinned) && !replacement {
			return nil, errors.New("resource does not match original or replacement")
		}
		if resource == spec.PendingResource {
			if spec.PendingUID != "" && current.UID != spec.PendingUID {
				return nil, errors.New("replacement update target changed")
			}
			if replacement || spec.PendingUID != "" {
				spec.DeleteConfirmed = true
			}
		}
	}
	return objects, nil
}
