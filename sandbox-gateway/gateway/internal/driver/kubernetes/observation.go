package kubernetes

import (
	"context"
	"errors"
	"slices"
	"sync"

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
		// A previous POST can win the name before the current one. It
		// accounts for that request only, never for the pending operation.
		if !matched && spec.Previous != nil && spec.CreateID != "" {
			matched = knownColdResource(spec, spec.PendingResource, obj)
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
	if spec.Previous != nil && spec.CreateID != "" && !knownColdResource(spec, "", dep) {
		return false, nil
	}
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
	if !d.matchesRuntimeSecret(spec, secret) {
		return false, nil
	}
	return true, d.checkBoundNamespace(ctx)
}

func (d *Driver) matchesRuntimeSecret(spec driver.Spec, secret *corev1.Secret) bool {
	if secret.DeletionTimestamp != nil || secret.Name != d.secretName(spec.ID) || !d.owns(secret, spec.ID) {
		return false
	}
	// A dispatched Deployment follows a successful Secret write. A
	// pinned Secret from an earlier operation cannot confirm its binding.
	if spec.Previous != nil && spec.CreateID != "" && spec.PendingResource == "" &&
		(!matchesOperation(secret.Annotations, spec) || !knownColdResource(spec, secretResource, secret)) {
		return false
	}
	return matchesRuntimeValues(spec.Env, secret, "")
}

func runtimeBinding(env map[string]string, key, generation string) string {
	return link.Agent{Generation: generation, Pool: env[link.PoolEnv], Instance: env[link.InstanceEnv], Key: key}.Binding()
}

func matchesRuntimeValues(env map[string]string, secret *corev1.Secret, priorBinding string) bool {
	value := func(key string) string {
		if v, ok := secret.StringData[key]; ok {
			return v
		}
		return string(secret.Data[key])
	}
	if priorBinding != "" && runtimeBinding(env, value(link.RunnerKeyEnv), value(link.GenerationEnv)) != priorBinding {
		return false
	}
	for _, key := range runtimeKeys {
		if priorBinding != "" && (key == link.RunnerKeyEnv || key == link.GenerationEnv) {
			continue
		}
		if value(key) != env[key] {
			return false
		}
	}
	return true
}

// A cold attempt can only account for its recorded step and the steps
// preceding it. An older operation authorizes only its exact pending write
// or an object whose identity was already pinned.
func knownColdResource(spec driver.Spec, resource string, obj metav1.Object) bool {
	actual := identity(obj)
	if actual.CreateID == "" || actual.ReinstallID != "" || obj.GetDeletionTimestamp() != nil {
		return false
	}
	if actual.CreateID != spec.CreateID && (actual.UID == "" || obj.GetResourceVersion() == "") {
		return false
	}
	if resource == spec.PendingResource && spec.PendingUID != "" && actual.UID != spec.PendingUID {
		return false
	}
	if prev := spec.Previous; prev != nil {
		if pinned, ok := prev.Resources[resource]; ok {
			if pinned == actual {
				return true
			}
			// The volume is retained unchanged. The Secret can be updated
			// in place, but a reused name cannot stand in for its UID.
			if pinned.CreateID == actual.CreateID || resource == volumeResource || (resource == secretResource && pinned.UID != actual.UID) {
				return false
			}
		}
		for _, w := range prev.Earlier {
			if w.Resource == resource && sameWrite(w.ResourceIdentity, actual) {
				return true
			}
		}
	}
	return actual.CreateID == spec.CreateID && (resource == spec.PendingResource ||
		resource == secretResource || spec.PendingResource == "")
}

// Verify the entire inventory before any mutation. Do not let a retry
// turn a foreign object into a retained prerequisite by recording its UID.
func (d *Driver) coldInventory(spec driver.Spec, objects checkedObjects) (*driver.ReplacementInventory, error) {
	if secret := objects[secretResource]; secret != nil && secret.GetName() != d.secretName(spec.ID) {
		return nil, errors.New("unexpected cold restore secret")
	}
	if pvc := objects[volumeResource]; pvc != nil && pvc.GetName() != d.pvcName(spec.ID) {
		return nil, errors.New("unexpected cold restore volume")
	}
	if spec.Previous != nil {
		if _, pinned := spec.Previous.Resources[volumeResource]; pinned && objects[volumeResource] == nil {
			return nil, errors.New("cold restore volume disappeared")
		}
	}
	for resource, obj := range objects {
		if obj != nil && !knownColdResource(spec, resource, obj) {
			return nil, errors.New("resource does not match a recorded cold restore")
		}
	}
	inventory, err := nextInventory(spec, objects)
	if err != nil {
		return nil, err
	}
	if secret, ok := objects[secretResource].(*corev1.Secret); ok {
		inventory.RetainedSecret = d.retainedSecret(spec, secret)
	}
	return inventory, nil
}

func (d *Driver) retainedSecret(spec driver.Spec, secret *corev1.Secret) *driver.RetainedSecret {
	if spec.PendingResource == "" && matchesOperation(secret.Annotations, spec) && d.matchesRuntimeSecret(spec, secret) {
		return &driver.RetainedSecret{
			ResourceVersion: secret.ResourceVersion,
			Binding:         runtimeBinding(spec.Env, spec.Env[link.RunnerKeyEnv], spec.Env[link.GenerationEnv]),
		}
	}
	// A failed removal can leave the same verified version in place.
	if spec.Previous != nil && originalResource(spec, secretResource, secret) {
		return spec.Previous.RetainedSecret
	}
	return nil
}

// Only a superseded Deployment can refer to the pre-update Secret. The
// update may still commit, so neither its UID nor its outcome is inferred
// from the presence of that Deployment.
func (d *Driver) matchesRepairSecret(spec driver.Spec, dep *appsv1.Deployment, secret *corev1.Secret, current bool) bool {
	if current || matchesOperation(secret.Annotations, spec) {
		return d.matchesRuntimeSecret(spec, secret)
	}
	if spec.PendingResource != secretResource || spec.PendingUID == "" || spec.Previous == nil ||
		!originalResource(spec, secretResource, secret) || identity(dep).CreateID != identity(secret).CreateID {
		return false
	}
	prior := spec.Previous.RetainedSecret
	return prior != nil && prior.Binding != "" && prior.ResourceVersion == secret.ResourceVersion &&
		matchesRuntimeValues(spec.Env, secret, prior.Binding)
}

// PrepareColdRepair never adopts a superseded Deployment, even when ready.
func (d *Driver) PrepareColdRepair(ctx context.Context, spec driver.Spec) (*driver.ColdRepair, error) {
	if spec.CreateID == "" {
		return d.prepareArchiveRepair(ctx, spec)
	}
	objects, err := d.replacementObjects(ctx, spec.ID)
	if err != nil || objects[""] == nil {
		return nil, err
	}
	inventory, err := d.coldInventory(spec, objects)
	if err != nil {
		return nil, err
	}
	dep := objects[""].(*appsv1.Deployment)
	secret, _ := objects[secretResource].(*corev1.Secret)
	pvc := objects[volumeResource]
	pod := dep.Spec.Template.Spec
	current := matchesOperation(dep.Spec.Template.Annotations, spec)
	if dep.Name != d.resourceName(spec.ID) || !usesRuntimeSecret(pod.Containers, d.secretName(spec.ID), spec.Image) ||
		secret == nil || !d.matchesRepairSecret(spec, dep, secret, current) || pvc == nil ||
		!slices.ContainsFunc(pod.Volumes, func(v corev1.Volume) bool {
			return v.Name == "data" && v.PersistentVolumeClaim != nil && v.PersistentVolumeClaim.ClaimName == pvc.GetName()
		}) {
		return nil, errors.New("cold restore workload does not match its prerequisites")
	}
	if current {
		if deploymentStatus(dep) == driver.StatusRunning && dep.Status.ObservedGeneration >= dep.Generation {
			return nil, driver.ErrColdReady
		}
		if dep.Status.ReadyReplicas != 0 {
			return nil, errors.New("cold restore readiness is not yet confirmed")
		}
		// Keep the binding available for adoption if the delete conflicts.
		// A later inventory failure must not enqueue this POST again.
		confirmed := identity(dep)
		inventory.Completed = &confirmed
	} else if spec.Previous != nil {
		inventory.Completed = spec.Previous.Completed
	}
	return d.deploymentRemoval(spec.ID, objects, inventory)
}

// A definite rejection settles the last request. Only a recorded earlier
// POST or its previously checkpointed UID can authorize a late Deployment.
func (d *Driver) prepareArchiveRepair(ctx context.Context, spec driver.Spec) (*driver.ColdRepair, error) {
	if spec.ReinstallID != "" || spec.Previous == nil || spec.Previous.Completed == nil {
		return nil, errors.New("missing settled restore operation")
	}
	objects, err := d.replacementCleanup(ctx, &spec)
	if err != nil || objects[""] == nil {
		return nil, err
	}
	if objects[""].GetName() != d.resourceName(spec.ID) || !originalResource(spec, "", objects[""]) {
		return nil, errors.New("deployment does not match an earlier request")
	}
	return d.deploymentRemoval(spec.ID, objects, spec.Previous)
}

func (d *Driver) deploymentRemoval(id string, objects checkedObjects, inventory *driver.ReplacementInventory) (*driver.ColdRepair, error) {
	dep := objects[""]
	if dep.GetUID() == "" || dep.GetResourceVersion() == "" {
		return nil, errors.New("missing cold restore deployment identity")
	}
	return &driver.ColdRepair{
		Inventory: inventory,
		Remove: func(ctx context.Context) error {
			return d.deleteDeployment(ctx, id, objects)
		},
	}, nil
}

var runtimeKeys = []string{link.GenerationEnv, link.RunnerKeyEnv, link.InstanceEnv, link.GatewayEnv, link.PoolEnv, link.RunnerCAEnv}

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

type runnerInventoryKey struct{}

type runnerInventory struct {
	namespace func() (string, error)
	pods      func() (*corev1.PodList, error)
}

// WithRunnerInventory shares the namespace and all PVC consumers across
// this list, including Pods without sandbox labels. Named objects stay fresh.
func (d *Driver) WithRunnerInventory(ctx context.Context) context.Context {
	return context.WithValue(ctx, runnerInventoryKey{}, runnerInventory{
		namespace: sync.OnceValues(func() (string, error) { return d.NamespaceUID(ctx) }),
		pods: sync.OnceValues(func() (*corev1.PodList, error) {
			return d.cs.CoreV1().Pods(d.opts.Namespace).List(ctx, metav1.ListOptions{})
		}),
	})
}

// VerifyRunner checks the live allocation after the creation journal has
// settled. A ready Deployment can still have a terminating predecessor.
func (d *Driver) VerifyRunner(ctx context.Context, spec driver.Spec) bool {
	return d.verifyRunner(ctx, spec, "")
}

// Registration and stream admission have checked all consumers of the PVC.
// Limit subsequent command checks to Pods of this sandbox.
func (d *Driver) VerifyRunnerCommand(ctx context.Context, spec driver.Spec) bool {
	return d.verifyRunner(ctx, spec, labels.Set(d.selector(spec.ID)).String())
}

func (d *Driver) verifyRunner(ctx context.Context, spec driver.Spec, selector string) bool {
	objects, err := d.replacementObjects(ctx, spec.ID)
	if err != nil {
		return false
	}
	dep, _ := objects[""].(*appsv1.Deployment)
	secret, _ := objects[secretResource].(*corev1.Secret)
	pvc, _ := objects[volumeResource].(*corev1.PersistentVolumeClaim)
	if dep == nil || dep.UID == "" || secret == nil || secret.UID == "" || pvc == nil || pvc.UID == "" {
		return false
	}
	if !d.matchesRuntimeSecret(spec, secret) || dep.Generation == 0 {
		return false
	}
	if dep.DeletionTimestamp != nil || dep.Spec.Replicas == nil || *dep.Spec.Replicas != 1 ||
		dep.Status.ObservedGeneration < dep.Generation || dep.Status.Replicas != 1 ||
		dep.Status.UpdatedReplicas != 1 || dep.Status.ReadyReplicas != 1 ||
		!d.matchesRunnerPod(spec, &dep.Spec.Template.Spec) {
		return false
	}
	if pvc.DeletionTimestamp != nil || pvc.Status.Phase != corev1.ClaimBound || pvc.Spec.VolumeName == "" ||
		pvc.Status.Capacity.Storage().Value() < d.resolveResources(spec.Resources).DiskGi<<30 ||
		!slices.Contains(pvc.Spec.AccessModes, corev1.ReadWriteOnce) {
		return false
	}
	pods, err := d.activeWorkspacePods(ctx, spec.ID, selector)
	if err != nil || len(pods) != 1 || ctx.Err() != nil {
		return false
	}
	pod := pods[0]
	return d.owns(pod, spec.ID) && pod.UID != "" && pod.DeletionTimestamp == nil && pod.Status.Phase == corev1.PodRunning &&
		slices.ContainsFunc(pod.Status.Conditions, func(c corev1.PodCondition) bool {
			return c.Type == corev1.PodReady && c.Status == corev1.ConditionTrue
		}) && d.matchesRunnerPod(spec, &pod.Spec)
}

// EnvFrom is resolved at Pod startup. The immutable allocation pin must
// agree with the saved Runner key independently of today's Secret contents.
func (d *Driver) matchesRunnerPod(spec driver.Spec, pod *corev1.PodSpec) bool {
	if len(pod.Containers) != 1 || !usesRuntimeSecret(pod.Containers, d.secretName(spec.ID), spec.Image) {
		return false
	}
	c := &pod.Containers[0]
	want, limits := d.runtimeResources(d.resolveResources(spec.Resources)).Limits, c.Resources.Limits
	if limits.Cpu().Cmp(*want.Cpu()) != 0 || limits.Memory().Cmp(*want.Memory()) != 0 || !pinsLaunch(c.Env, spec) {
		return false
	}
	mounted := func(path, sub string) bool {
		return slices.ContainsFunc(c.VolumeMounts, func(m corev1.VolumeMount) bool {
			return m.Name == "data" && !m.ReadOnly && m.MountPath == path && m.SubPath == sub && m.SubPathExpr == ""
		})
	}
	return slices.ContainsFunc(pod.Volumes, func(v corev1.Volume) bool {
		claim := v.PersistentVolumeClaim
		return v.Name == "data" && claim != nil && !claim.ReadOnly && claim.ClaimName == d.pvcName(spec.ID)
	}) && mounted(spec.WorkspaceDir, "workspace") && mounted(driver.SourceDir(spec.WorkspaceDir), "source")
}

func pinsLaunch(env []corev1.EnvVar, spec driver.Spec) bool {
	key := spec.Env[link.RunnerKeyEnv]
	if key == "" || spec.Env[link.GenerationEnv] == "" || spec.WorkspaceDir == "" {
		return false
	}
	allocation := bootAllocation(key)
	var pinned, workspace bool
	for _, v := range env {
		switch v.Name {
		case allocation.Name:
			if pinned || v != allocation {
				return false
			}
			pinned = true
		case "WORKSPACE_DIR":
			if workspace || v.Value != spec.WorkspaceDir || v.ValueFrom != nil {
				return false
			}
			workspace = true
		}
	}
	return pinned && workspace
}
