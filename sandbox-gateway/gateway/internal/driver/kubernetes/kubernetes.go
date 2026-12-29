package kubernetes

import (
	"cmp"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"sandbox-gateway/internal/driver"

	"github.com/rs/zerolog/log"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/metadata"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
	"k8s.io/client-go/util/flowcontrol"

	"github.com/cocofhu/grasp/link"
)

const (
	secretResource      = "secrets"
	volumeResource      = "persistentvolumeclaims"
	createAnnotation    = "sandbox-gateway.io/create"
	reinstallAnnotation = "sandbox-gateway.io/reinstall"
	managedByLabel      = "grasp-gateway"
	sandboxContainer    = "sandbox"
	defaultLogsTail     = 5000
)

// podLogReader reads a pod container log stream (overridable in unit tests).
// The default implementation uses client-go GetLogs().Stream.
type podLogReader func(ctx context.Context, namespace, podName string, opts *corev1.PodLogOptions) (string, error)

// Options configures the kubernetes driver.
type Options struct {
	InCluster          bool
	Kubeconfig         string
	Namespace          string
	NamePrefix         string
	InstallationID     string
	StorageClass       string
	DataDiskGi         int64 // default PVC size fallback
	PVCAnnotations     map[string]string
	ImagePullSecret    string
	ImagePullPolicy    string
	CPUCores           float64 // default CPU limit fallback
	MemoryMB           int64   // default memory limit fallback
	CPURequestCores    float64 // fixed request; >0 preferred over ratio
	MemoryRequestMB    int64
	CPURequestRatio    float64
	MemoryRequestRatio float64
}

type Driver struct {
	cs             kubernetes.Interface
	secretMetadata metadata.ResourceInterface
	opts           Options
	getPodLogs     podLogReader
	apiServer      string
	boundUID       atomic.Pointer[string]
}

// New builds a kubernetes driver from a kubeconfig or in-cluster config.
func New(o Options) (*Driver, error) {
	o = withDefaults(o)
	cfg, err := loadConfig(o)
	if err != nil {
		return nil, err
	}
	return newForConfig(o, cfg)
}

func newForConfig(o Options, cfg *rest.Config) (*Driver, error) {
	// One live Runner check reads the Deployment, Secret, PVC, namespace
	// and Pods. At client-go's default 5 QPS that can cost a full second
	// after the burst. Allow five checks per second and two seconds of
	// burst across all API groups and metadata on this driver.
	cfg.RateLimiter = flowcontrol.NewTokenBucketRateLimiter(25, 50)
	cs, err := kubernetes.NewForConfig(cfg)
	if err != nil {
		return nil, fmt.Errorf("create k8s client: %w", err)
	}
	meta, err := metadata.NewForConfig(cfg)
	if err != nil {
		return nil, err
	}
	d := NewFromClient(cs, o)
	d.secretMetadata = meta.Resource(corev1.SchemeGroupVersion.WithResource(secretResource)).Namespace(o.Namespace)
	d.apiServer = cfg.Host
	return d, nil
}

// NewFromClient builds a Driver over an existing client (used by unit tests
// with client-go's fake clientset).
func NewFromClient(cs kubernetes.Interface, o Options) *Driver {
	d := &Driver{cs: cs, opts: withDefaults(o)}
	d.getPodLogs = d.defaultGetPodLogs
	return d
}

func (d *Driver) defaultGetPodLogs(ctx context.Context, namespace, podName string, opts *corev1.PodLogOptions) (string, error) {
	stream, err := d.cs.CoreV1().Pods(namespace).GetLogs(podName, opts).Stream(ctx)
	if err != nil {
		return "", err
	}
	return drainLogStream(stream)
}

// drainLogStream reads a pod log stream to completion and closes it.
func drainLogStream(stream io.ReadCloser) (string, error) {
	defer func() { _ = stream.Close() }()
	b, err := io.ReadAll(stream)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func withDefaults(o Options) Options {
	if o.Namespace == "" {
		o.Namespace = "sandboxes"
	}
	if o.NamePrefix == "" {
		o.NamePrefix = "sbx-"
	}
	if o.ImagePullPolicy == "" {
		o.ImagePullPolicy = "IfNotPresent"
	}
	if o.DataDiskGi == 0 {
		o.DataDiskGi = 25
	}
	if o.CPUCores <= 0 {
		o.CPUCores = 2
	}
	if o.MemoryMB <= 0 {
		o.MemoryMB = 4096
	}
	if o.CPURequestRatio <= 0 {
		o.CPURequestRatio = 0.25
	}
	if o.MemoryRequestRatio <= 0 {
		o.MemoryRequestRatio = 0.25
	}
	return o
}

func loadConfig(o Options) (*rest.Config, error) {
	if o.InCluster {
		return rest.InClusterConfig()
	}
	kubeconfig := o.Kubeconfig
	if kubeconfig == "" {
		if home, err := os.UserHomeDir(); err == nil {
			kubeconfig = filepath.Join(home, ".kube", "config")
		}
	}
	return clientcmd.BuildConfigFromFlags("", kubeconfig)
}

func (d *Driver) Name() string { return "kubernetes" }

func (d *Driver) Target() driver.Target {
	return driver.Target{Kind: d.Name(), Endpoint: d.apiServer, Namespace: d.opts.Namespace, NamespaceIdentity: d}
}

func (d *Driver) NamespaceUID(ctx context.Context) (string, error) {
	if list, ok := ctx.Value(runnerInventoryKey{}).(runnerInventory); ok {
		return list.namespace()
	}
	bounded, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	ns, err := d.cs.CoreV1().Namespaces().Get(bounded, d.opts.Namespace, metav1.GetOptions{})
	if err != nil {
		return "", fmt.Errorf("read sandbox namespace identity: %w", err)
	}
	if ns.UID == "" || ns.DeletionTimestamp != nil {
		return "", fmt.Errorf("sandbox namespace %q has no active identity", d.opts.Namespace)
	}
	// ValidateStore reads the UID before admission starts. Pin that identity
	// for the lifetime of this client, including detached allocation steps.
	uid := string(ns.UID)
	d.boundUID.CompareAndSwap(nil, &uid)
	if *d.boundUID.Load() != uid {
		return "", fmt.Errorf("sandbox namespace %q was replaced", ns.Name)
	}
	return uid, nil
}

func (d *Driver) checkBoundNamespace(ctx context.Context) error {
	if d.boundUID.Load() == nil {
		return nil
	}
	_, err := d.NamespaceUID(ctx)
	return err
}

func (d *Driver) resourceName(id string) string { return d.opts.NamePrefix + id }
func (d *Driver) secretName(id string) string   { return d.opts.NamePrefix + id + "-env" }
func (d *Driver) pvcName(id string) string      { return d.opts.NamePrefix + id + "-data" }

func (d *Driver) selector(id string) map[string]string {
	return map[string]string{
		"app.kubernetes.io/managed-by": d.managedBy(),
		"sandbox-gateway.io/id":        id,
	}
}

func (d *Driver) managedBy() string {
	if d.opts.InstallationID == "" {
		return managedByLabel
	}
	return managedByLabel + "-" + d.opts.InstallationID
}

func (d *Driver) Create(ctx context.Context, spec driver.Spec) (*driver.Handle, error) {
	return d.CreateTracked(ctx, spec, nil)
}

type writeCheckpoint func(resource, uid string) error

func (d *Driver) checkpointPrerequisite(ctx context.Context, save writeCheckpoint, resource, uid string) error {
	if save == nil {
		return nil
	}
	if err := save(resource, uid); err != nil {
		return err
	}
	// A database round trip separates the inventory read from the write.
	return d.checkBoundNamespace(ctx)
}

func (d *Driver) CreateTracked(ctx context.Context, spec driver.Spec, checkpoint func(string, string) error) (*driver.Handle, error) {
	save := writeCheckpoint(checkpoint)
	ns := d.opts.Namespace
	id := spec.ID
	res := d.resolveResources(spec.Resources)
	step := func(name string, fn func() error) error {
		start := time.Now()
		log.Info().Str("sandbox_id", id).Str("step", name).Msg("k8s create step start")
		err := fn()
		ev := log.Info().Str("sandbox_id", id).Str("step", name).Int64("cost_ms", time.Since(start).Milliseconds())
		if err != nil {
			log.Error().Err(err).Str("sandbox_id", id).Str("step", name).Int64("cost_ms", time.Since(start).Milliseconds()).Msg("k8s create step failed")
			return err
		}
		ev.Msg("k8s create step ok")
		return nil
	}

	if err := step("ensure_namespace", func() error { return d.ensureNamespace(ctx, ns) }); err != nil {
		return nil, err
	}
	if err := step("ensure_secret", func() error {
		return d.ensureSecret(ctx, spec, save)
	}); err != nil {
		return nil, err
	}
	if err := step("ensure_pvc", func() error { return d.ensurePVC(ctx, spec, res.DiskGi, save) }); err != nil {
		return nil, err
	}
	if err := step("ensure_deployment", func() error {
		if save != nil {
			if err := save("", ""); err != nil {
				return err
			}
		}
		return d.ensureDeployment(ctx, spec, res)
	}); err != nil {
		return nil, err
	}
	return &driver.Handle{ID: id, Name: d.resourceName(id), Namespace: ns, Status: driver.StatusPending}, nil
}

func (d *Driver) resolveResources(r driver.Resources) driver.Resources {
	if r.CPUCores <= 0 {
		r.CPUCores = d.opts.CPUCores
	}
	if r.MemoryMB <= 0 {
		r.MemoryMB = d.opts.MemoryMB
	}
	if r.DiskGi <= 0 {
		r.DiskGi = d.opts.DataDiskGi
	}
	return r
}

func (d *Driver) cpuRequest(limitCores float64) float64 {
	const minRequest = 0.05
	if fixed := d.opts.CPURequestCores; fixed > 0 {
		request := fixed
		if request < minRequest {
			request = minRequest
		}
		if request > limitCores {
			return limitCores
		}
		return request
	}
	ratio := d.opts.CPURequestRatio
	if ratio <= 0 {
		ratio = 0.25
	}
	if ratio > 1 {
		ratio = 1
	}
	request := limitCores * ratio
	if request < minRequest {
		return minRequest
	}
	if request > limitCores {
		return limitCores
	}
	return request
}

func (d *Driver) memoryRequest(limitMB int64) int64 {
	const minRequest int64 = 128
	if fixed := d.opts.MemoryRequestMB; fixed > 0 {
		request := fixed
		if request < minRequest {
			request = minRequest
		}
		if request > limitMB {
			return limitMB
		}
		return request
	}
	ratio := d.opts.MemoryRequestRatio
	if ratio <= 0 {
		ratio = 0.25
	}
	if ratio > 1 {
		ratio = 1
	}
	request := int64(float64(limitMB) * ratio)
	if request < minRequest {
		return minRequest
	}
	if request > limitMB {
		return limitMB
	}
	return request
}

// namespaceLabels for sandbox namespaces. Pod Security Admission must allow
// privileged (DinD needs securityContext.privileged=true).
func namespaceLabels() map[string]string {
	return map[string]string{
		"app.kubernetes.io/managed-by":       managedByLabel,
		"pod-security.kubernetes.io/enforce": "privileged",
		"pod-security.kubernetes.io/audit":   "privileged",
		"pod-security.kubernetes.io/warn":    "privileged",
	}
}

func (d *Driver) ensureNamespace(ctx context.Context, ns string) error {
	want := namespaceLabels()
	existing, err := d.cs.CoreV1().Namespaces().Get(ctx, ns, metav1.GetOptions{})
	if bound := d.boundUID.Load(); bound != nil {
		if err != nil {
			return err
		}
		if existing.DeletionTimestamp != nil || string(existing.UID) != *bound {
			return fmt.Errorf("sandbox namespace %q no longer matches the bound pool", ns)
		}
	}
	if err == nil {
		if existing.Labels == nil {
			existing.Labels = map[string]string{}
		}
		changed := false
		for k, v := range want {
			if existing.Labels[k] != v {
				existing.Labels[k] = v
				changed = true
			}
		}
		if !changed {
			return nil
		}
		_, err = d.cs.CoreV1().Namespaces().Update(ctx, existing, metav1.UpdateOptions{})
		return err
	}
	if !apierrors.IsNotFound(err) {
		return err
	}
	_, err = d.cs.CoreV1().Namespaces().Create(ctx, &corev1.Namespace{
		ObjectMeta: metav1.ObjectMeta{Name: ns, Labels: want},
	}, metav1.CreateOptions{})
	if apierrors.IsAlreadyExists(err) {
		return nil
	}
	return err
}

func operationAnnotations(spec driver.Spec) map[string]string {
	if spec.ReinstallID != "" {
		return map[string]string{reinstallAnnotation: spec.ReinstallID}
	}
	if spec.CreateID != "" {
		return map[string]string{createAnnotation: spec.CreateID}
	}
	return nil
}

// Only classify errors returned by the write itself. A failed lookup, a
// policy rejection or a validation error cannot hide an accepted write.
func writeResult(spec driver.Spec, resource string, err error) error {
	if err == nil || (spec.CreateID == "" && spec.ReinstallID == "") {
		return err
	}
	var status apierrors.APIStatus
	var transport net.Error
	if errors.As(err, &status) {
		if status.Status().Code < 500 && !apierrors.IsTimeout(err) {
			return err
		}
	} else if resource != "" && !errors.As(err, &transport) && !errors.Is(err, context.Canceled) &&
		!errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return err
	}
	if resource != "" {
		return &driver.PendingWrite{Resource: resource, Cause: err}
	}
	return errors.Join(driver.ErrCreateUncertain, err)
}

func (d *Driver) ensureSecret(ctx context.Context, spec driver.Spec, save writeCheckpoint) error {
	id := spec.ID
	if err := d.checkBoundNamespace(ctx); err != nil {
		return err
	}
	name := d.secretName(id)
	sec := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: d.opts.Namespace, Labels: d.selector(id), Annotations: operationAnnotations(spec)},
		StringData: spec.Env,
	}
	secrets := d.cs.CoreV1().Secrets(d.opts.Namespace)
	// Choose the write before saving its checkpoint. An existing Secret
	// can only be updated with the UID and version we just observed.
	current, err := secrets.Get(ctx, name, metav1.GetOptions{})
	if err == nil {
		return d.updateSecret(ctx, spec, sec, current, save)
	}
	if !apierrors.IsNotFound(err) {
		return err
	}
	if err := d.checkpointPrerequisite(ctx, save, secretResource, ""); err != nil {
		return err
	}
	_, err = secrets.Create(ctx, sec, metav1.CreateOptions{})
	if spec.ReinstallID != "" || !apierrors.IsAlreadyExists(err) {
		return writeResult(spec, secretResource, err)
	}
	current, err = secrets.Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return err
	}
	return d.updateSecret(ctx, spec, sec, current, save)
}

func (d *Driver) updateSecret(ctx context.Context, spec driver.Spec, sec, current *corev1.Secret, save writeCheckpoint) error {
	if !d.owns(current, spec.ID) || !originalResource(spec, secretResource, current) ||
		(spec.ReinstallID != "" && (current.UID == "" || current.ResourceVersion == "")) {
		return errors.New("cannot update a different sandbox secret")
	}
	sec.ResourceVersion, sec.UID = current.ResourceVersion, current.UID
	if err := d.checkpointPrerequisite(ctx, save, secretResource, string(current.UID)); err != nil {
		return err
	}
	_, err := d.cs.CoreV1().Secrets(d.opts.Namespace).Update(ctx, sec, metav1.UpdateOptions{})
	result := writeResult(spec, secretResource, err)
	var pending *driver.PendingWrite
	if errors.As(result, &pending) {
		pending.UID = string(current.UID)
	}
	return result
}

func (d *Driver) ensurePVC(ctx context.Context, spec driver.Spec, diskGi int64, save writeCheckpoint) error {
	id := spec.ID
	if err := d.checkBoundNamespace(ctx); err != nil {
		return err
	}
	name := d.pvcName(id)
	current, err := d.cs.CoreV1().PersistentVolumeClaims(d.opts.Namespace).Get(ctx, name, metav1.GetOptions{})
	if err == nil {
		if !d.owns(current, id) || !originalResource(spec, volumeResource, current) {
			return errors.New("cannot reuse another installation's volume")
		}
		return nil
	}
	if !apierrors.IsNotFound(err) {
		return err
	}
	if diskGi <= 0 {
		diskGi = d.opts.DataDiskGi
	}
	pvc := &corev1.PersistentVolumeClaim{
		ObjectMeta: metav1.ObjectMeta{
			Name:        name,
			Namespace:   d.opts.Namespace,
			Labels:      d.selector(id),
			Annotations: copyStringMap(d.opts.PVCAnnotations),
		},
		Spec: corev1.PersistentVolumeClaimSpec{
			AccessModes: []corev1.PersistentVolumeAccessMode{corev1.ReadWriteOnce},
			Resources: corev1.VolumeResourceRequirements{
				Requests: corev1.ResourceList{
					corev1.ResourceStorage: resource.MustParse(fmt.Sprintf("%dGi", diskGi)),
				},
			},
		},
	}
	for key, value := range operationAnnotations(spec) {
		if pvc.Annotations == nil {
			pvc.Annotations = make(map[string]string)
		}
		pvc.Annotations[key] = value
	}
	if d.opts.StorageClass != "" {
		sc := d.opts.StorageClass
		pvc.Spec.StorageClassName = &sc
	}
	if err := d.checkpointPrerequisite(ctx, save, volumeResource, ""); err != nil {
		return err
	}
	_, err = d.cs.CoreV1().PersistentVolumeClaims(d.opts.Namespace).Create(ctx, pvc, metav1.CreateOptions{})
	if apierrors.IsAlreadyExists(err) {
		current, err = d.cs.CoreV1().PersistentVolumeClaims(d.opts.Namespace).Get(ctx, name, metav1.GetOptions{})
		if err == nil && (!d.owns(current, id) || !originalResource(spec, volumeResource, current)) {
			return errors.New("cannot reuse another installation's volume")
		}
		return err
	}
	return writeResult(spec, volumeResource, err)
}

func (d *Driver) runtimeResources(resLimits driver.Resources) corev1.ResourceRequirements {
	cpuLimit := resource.MustParse(fmt.Sprintf("%.2f", resLimits.CPUCores))
	cpuReq := resource.MustParse(fmt.Sprintf("%.2f", d.cpuRequest(resLimits.CPUCores)))
	memLimit := resource.MustParse(fmt.Sprintf("%dMi", resLimits.MemoryMB))
	memReq := resource.MustParse(fmt.Sprintf("%dMi", d.memoryRequest(resLimits.MemoryMB)))
	return corev1.ResourceRequirements{
		Limits: corev1.ResourceList{
			corev1.ResourceCPU:    cpuLimit,
			corev1.ResourceMemory: memLimit,
		},
		Requests: corev1.ResourceList{
			corev1.ResourceCPU:    cpuReq,
			corev1.ResourceMemory: memReq,
		},
	}
}

func (d *Driver) ensureDeployment(ctx context.Context, spec driver.Spec, resLimits driver.Resources) error {
	if err := d.checkBoundNamespace(ctx); err != nil {
		return err
	}
	id := spec.ID
	name := d.resourceName(id)
	labels := d.selector(id)

	res := d.runtimeResources(resLimits)
	replicas := int32(1)
	privileged := true
	container := corev1.Container{
		Name:            "sandbox",
		Image:           spec.Image,
		ImagePullPolicy: corev1.PullPolicy(d.opts.ImagePullPolicy),
		EnvFrom:         []corev1.EnvFromSource{{SecretRef: &corev1.SecretEnvSource{LocalObjectReference: corev1.LocalObjectReference{Name: d.secretName(id)}}}},
		Resources:       res,
		SecurityContext: &corev1.SecurityContext{Privileged: &privileged},
		// Persist workspace, sources and tool caches + /tmp on the sandbox PVC (subPaths).
		// /tmp must sit on the PVC: the container rootfs is often overlay with
		// multi-hundred-ms fsync, which makes sqlite/go test / mktemp workloads crawl.
		VolumeMounts: []corev1.VolumeMount{
			{Name: "data", MountPath: cmp.Or(spec.WorkspaceDir, "/root/workspace"), SubPath: "workspace"},
			{Name: "data", MountPath: driver.SourceDir(cmp.Or(spec.WorkspaceDir, "/root/workspace")), SubPath: "source"},
			{Name: "data", MountPath: "/root/.cache", SubPath: "cache"},
			{Name: "data", MountPath: "/root/.npm", SubPath: "npm"},
			{Name: "data", MountPath: "/root/.m2", SubPath: "m2"},
			{Name: "data", MountPath: "/root/go/pkg/mod", SubPath: "go-mod"},
			{Name: "data", MountPath: "/var/lib/docker", SubPath: "docker"},
			{Name: "data", MountPath: "/var/lib/buildkit", SubPath: "buildkit"},
			{Name: "data", MountPath: "/tmp", SubPath: "tmp"},
		},
	}
	// Pin the allocation outside the mutable Secret. A late Deployment
	// must not bootstrap using a newer allocation's replacement Secret.
	if key := spec.Env[link.RunnerKeyEnv]; key != "" {
		container.Env = append(container.Env, bootAllocation(key))
	}
	if spec.WorkspaceDir != "" {
		container.Env = append(container.Env, corev1.EnvVar{Name: "WORKSPACE_DIR", Value: spec.WorkspaceDir})
	}

	// The workspace is a PVC subPath. Override any image or EnvFrom hint.
	container.Env = append(container.Env, corev1.EnvVar{Name: link.TmpfsWorkspaceEnv})

	dep := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: d.opts.Namespace, Labels: labels},
		Spec: appsv1.DeploymentSpec{
			Replicas: &replicas,
			Selector: &metav1.LabelSelector{MatchLabels: labels},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: labels},
				Spec: corev1.PodSpec{
					Containers: []corev1.Container{container},
					Volumes: []corev1.Volume{
						{Name: "data", VolumeSource: corev1.VolumeSource{PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{ClaimName: d.pvcName(id)}}},
					},
				},
			},
		},
	}
	dep.Spec.Template.Annotations = operationAnnotations(spec)
	if d.opts.ImagePullSecret != "" {
		dep.Spec.Template.Spec.ImagePullSecrets = []corev1.LocalObjectReference{{Name: d.opts.ImagePullSecret}}
	}

	_, err := d.cs.AppsV1().Deployments(d.opts.Namespace).Create(ctx, dep, metav1.CreateOptions{})
	// Never stamp a new operation ID onto an existing Deployment.
	if apierrors.IsAlreadyExists(err) && spec.ReinstallID == "" && spec.CreateID == "" {
		_, err = d.cs.AppsV1().Deployments(d.opts.Namespace).Update(ctx, dep, metav1.UpdateOptions{})
	}
	return writeResult(spec, "", err)
}

func bootAllocation(key string) corev1.EnvVar {
	return corev1.EnvVar{Name: "GRASP_BOOT_ALLOCATION", Value: fmt.Sprintf("%x", sha256.Sum256([]byte(key)))}
}

func (d *Driver) Start(ctx context.Context, id string) error {
	if err := d.scale(ctx, id, 1); err != nil {
		return err
	}
	return nil
}

func (d *Driver) Stop(ctx context.Context, id string) error {
	if err := d.scale(ctx, id, 0); err != nil {
		return err
	}
	return d.waitStopped(ctx, id)
}

func (d *Driver) scale(ctx context.Context, id string, replicas int32) error {
	if err := d.checkBoundNamespace(ctx); err != nil {
		return err
	}
	name := d.resourceName(id)
	dep, err := d.cs.AppsV1().Deployments(d.opts.Namespace).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return err
	}
	dep.Spec.Replicas = &replicas
	_, err = d.cs.AppsV1().Deployments(d.opts.Namespace).Update(ctx, dep, metav1.UpdateOptions{})
	return err
}

func (d *Driver) ReinstallID(ctx context.Context, id string) (string, error) {
	if err := d.checkBoundNamespace(ctx); err != nil {
		return "", err
	}
	dep, err := d.cs.AppsV1().Deployments(d.opts.Namespace).Get(ctx, d.resourceName(id), metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if dep.DeletionTimestamp != nil || !d.owns(dep, id) || !labels.SelectorFromSet(d.selector(id)).Matches(labels.Set(dep.Spec.Template.Labels)) {
		return "", nil
	}
	return dep.Spec.Template.Annotations[reinstallAnnotation], nil
}

// Reinstall rebuilds the Deployment (and optionally the data PVC), keeping
// on this driver; the pool bootstrap ticket travels through the Secret.
func (d *Driver) Reinstall(ctx context.Context, spec driver.Spec, preserveData bool) error {
	return d.reinstall(ctx, spec, preserveData, nil, nil)
}

func (d *Driver) deleteDeployment(ctx context.Context, id string, write checkedObjects) error {
	ns := d.opts.Namespace
	name := d.resourceName(id)
	fg := metav1.DeletePropagationForeground
	deployments := d.cs.AppsV1().Deployments(ns)
	dep, err := write.lookup("", func() (metav1.Object, error) {
		return deployments.Get(ctx, name, metav1.GetOptions{})
	})
	if err != nil || dep == nil {
		return ignoreNotFound(err)
	}
	opts, err := d.deletionOptions(ctx, id, dep)
	if err != nil {
		return err
	}
	opts.PropagationPolicy = &fg
	err = deployments.Delete(ctx, name, opts)
	if err != nil && !apierrors.IsNotFound(err) {
		return err
	}
	return d.waitDeploymentGone(ctx, name, 2*time.Minute)
}

func (d *Driver) deletePVC(ctx context.Context, id string, write checkedObjects) error {
	ns := d.opts.Namespace
	name := d.pvcName(id)
	volumes := d.cs.CoreV1().PersistentVolumeClaims(ns)
	pvc, err := write.lookup(volumeResource, func() (metav1.Object, error) {
		return volumes.Get(ctx, name, metav1.GetOptions{})
	})
	if err != nil || pvc == nil {
		return ignoreNotFound(err)
	}
	opts, err := d.deletionOptions(ctx, id, pvc)
	if err != nil {
		return err
	}
	err = volumes.Delete(ctx, name, opts)
	if err != nil && !apierrors.IsNotFound(err) {
		return err
	}
	return d.waitPVCGone(ctx, name, 2*time.Minute)
}

func (d *Driver) waitDeploymentGone(ctx context.Context, name string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		_, err := d.cs.AppsV1().Deployments(d.opts.Namespace).Get(ctx, name, metav1.GetOptions{})
		if apierrors.IsNotFound(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("deployment %s still present after %s", name, timeout)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
}

func (d *Driver) waitPVCGone(ctx context.Context, name string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		_, err := d.cs.CoreV1().PersistentVolumeClaims(d.opts.Namespace).Get(ctx, name, metav1.GetOptions{})
		if apierrors.IsNotFound(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("pvc %s still present after %s", name, timeout)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
}

func (d *Driver) Get(ctx context.Context, id string) (*driver.Handle, error) {
	st, err := d.Status(ctx, id)
	if err != nil {
		return nil, err
	}
	h := &driver.Handle{ID: id, Name: d.resourceName(id), Namespace: d.opts.Namespace, Status: st}
	return h, nil
}

// Use metadata only for inventory. The injected client used by tests has
// no separate metadata transport.
func (d *Driver) listSecretMetadata(ctx context.Context, opts metav1.ListOptions) ([]metav1.PartialObjectMetadata, error) {
	if d.secretMetadata != nil {
		items, err := d.secretMetadata.List(ctx, opts)
		if err != nil {
			return nil, err
		}
		return items.Items, nil
	}
	secrets, err := d.cs.CoreV1().Secrets(d.opts.Namespace).List(ctx, opts)
	if err != nil {
		return nil, err
	}
	items := make([]metav1.PartialObjectMetadata, len(secrets.Items))
	for i := range secrets.Items {
		items[i].ObjectMeta = secrets.Items[i].ObjectMeta
	}
	return items, nil
}

func (d *Driver) List(ctx context.Context) ([]*driver.Handle, error) {
	sel := "app.kubernetes.io/managed-by=" + d.managedBy()
	ns := d.opts.Namespace
	opts := metav1.ListOptions{LabelSelector: sel}

	deps, err := d.cs.AppsV1().Deployments(ns).List(ctx, opts)
	if err != nil {
		return nil, err
	}
	// Also scan PVCs so orphan data volumes (deployment already gone) are
	// visible to SweepOrphans and get cleaned via Destroy.
	pvcs, err := d.cs.CoreV1().PersistentVolumeClaims(ns).List(ctx, opts)
	if err != nil {
		return nil, err
	}

	// Secret-only discovery is optional. Bound it independently so a stalled
	// metadata endpoint cannot consume the time needed to verify and remove
	// the Deployment and volume candidates already collected.
	budget := 5 * time.Second
	if deadline, ok := ctx.Deadline(); ok {
		budget = min(budget, time.Until(deadline)/5)
	}
	metadataCtx, cancel := context.WithTimeout(ctx, budget)
	secrets, secretErr := d.listSecretMetadata(metadataCtx, opts)
	cancel()
	if apierrors.IsForbidden(secretErr) {
		// Minimal roles can still confirm named Secrets on every delete.
		log.Debug().Str("namespace", ns).Msg("Secret-only orphan discovery unavailable")
		secretErr = nil
	}

	byID := map[string]*driver.Handle{}
	remember := func(id, name string, st driver.Status, created time.Time) {
		if id == "" {
			return
		}
		if h, ok := byID[id]; ok {
			if h.Name == "" && name != "" {
				h.Name = name
			}
			if h.Status == "" && st != "" {
				h.Status = st
			}
			if !created.IsZero() && (h.CreatedAt.IsZero() || created.Before(h.CreatedAt)) {
				h.CreatedAt = created
			}
			return
		}
		if name == "" {
			name = d.resourceName(id)
		}
		byID[id] = &driver.Handle{
			ID:        id,
			Name:      name,
			Namespace: ns,
			Status:    st,
			CreatedAt: created,
		}
	}

	for i := range deps.Items {
		dep := &deps.Items[i]
		id := dep.Labels["sandbox-gateway.io/id"]
		if id == "" {
			id = strings.TrimPrefix(dep.Name, d.opts.NamePrefix)
		}
		remember(id, dep.Name, deploymentStatus(dep), dep.CreationTimestamp.Time)
	}
	for i := range pvcs.Items {
		pvc := &pvcs.Items[i]
		id := pvc.Labels["sandbox-gateway.io/id"]
		if id == "" {
			id = strings.TrimSuffix(strings.TrimPrefix(pvc.Name, d.opts.NamePrefix), "-data")
		}
		remember(id, d.resourceName(id), "", pvc.CreationTimestamp.Time)
	}

	for i := range secrets {
		secret := &secrets[i]
		id := secret.Labels["sandbox-gateway.io/id"]
		if id != "" && secret.Name == d.secretName(id) && d.owns(secret, id) {
			remember(id, d.resourceName(id), "", secret.CreationTimestamp.Time)
		}
	}

	handles := make([]*driver.Handle, 0, len(byID))
	for _, h := range byID {
		handles = append(handles, h)
	}
	// A Secret inventory outage does not invalidate Deployment or PVC observations.
	return handles, secretErr
}

func (d *Driver) Status(ctx context.Context, id string) (driver.Status, error) {
	if err := d.checkBoundNamespace(ctx); err != nil {
		return driver.StatusError, err
	}
	dep, err := d.cs.AppsV1().Deployments(d.opts.Namespace).Get(ctx, d.resourceName(id), metav1.GetOptions{})
	if err != nil {
		if apierrors.IsNotFound(err) {
			return driver.StatusNotFound, nil
		}
		return driver.StatusError, err
	}
	status := deploymentStatus(dep)
	if status == driver.StatusStopped {
		stopped, err := d.observedStopped(ctx, id, dep)
		if err != nil {
			return driver.StatusError, err
		}
		if !stopped {
			return driver.StatusPending, nil
		}
	}
	return status, nil
}

func deploymentStatus(dep *appsv1.Deployment) driver.Status {
	desired := int32(0)
	if dep.Spec.Replicas != nil {
		desired = *dep.Spec.Replicas
	}
	if desired == 0 {
		return driver.StatusStopped
	}
	if dep.Status.ReadyReplicas > 0 {
		return driver.StatusRunning
	}
	return driver.StatusPending
}

// Logs returns combined sandbox-container stdout/stderr via client-go GetLogs
// (non-follow). Semantics align with the docker driver: merge streams, honor
// tail (≤0 → 5000), empty success vs not-found/API failure are distinguishable.
func (d *Driver) Logs(ctx context.Context, id string, tail int) (string, error) {
	if tail <= 0 {
		tail = defaultLogsTail
	}
	ns := d.opts.Namespace
	list, err := d.cs.CoreV1().Pods(ns).List(ctx, metav1.ListOptions{
		LabelSelector: labels.Set(d.selector(id)).String(),
	})
	if err != nil {
		return "", fmt.Errorf("list pods for sandbox %s: %w", id, err)
	}
	pod := pickPodForLogs(list.Items)
	if pod == nil {
		return "", fmt.Errorf("sandbox %s not found", id)
	}
	tailLines := int64(tail)
	opts := &corev1.PodLogOptions{
		Container: sandboxContainer,
		Follow:    false,
		TailLines: &tailLines,
	}
	out, err := d.getPodLogs(ctx, ns, pod.Name, opts)
	if err != nil {
		return "", fmt.Errorf("kubernetes logs: %w", err)
	}
	return out, nil
}

// pickPodForLogs prefers a Running pod; otherwise picks the newest by
// CreationTimestamp. Returns nil when the list is empty.
func pickPodForLogs(pods []corev1.Pod) *corev1.Pod {
	if len(pods) == 0 {
		return nil
	}
	var best *corev1.Pod
	for i := range pods {
		p := &pods[i]
		if p.Status.Phase != corev1.PodRunning {
			continue
		}
		if best == nil || p.CreationTimestamp.After(best.CreationTimestamp.Time) {
			best = p
		}
	}
	if best != nil {
		return best
	}
	best = &pods[0]
	for i := 1; i < len(pods); i++ {
		p := &pods[i]
		if p.CreationTimestamp.After(best.CreationTimestamp.Time) {
			best = p
		}
	}
	return best
}

func ignoreNotFound(err error) error {
	if err == nil || apierrors.IsNotFound(err) {
		return nil
	}
	return err
}

func copyStringMap(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}
