package service

import (
	"context"
	"encoding/base64"
	"encoding/pem"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"sandbox-gateway/internal/driver"
	"sandbox-gateway/internal/models"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	clientfake "k8s.io/client-go/kubernetes/fake"

	"github.com/cocofhu/grasp/link"
	"github.com/cocofhu/grasp/link/linktest"
)

// EnvFrom is read once per container. Readiness can change without a new Pod.
func TestRunnerKubernetesPendingKeepsLaunch(t *testing.T) {
	checkPendingLaunch(t, "")
}

func TestRunnerKubernetesPendingPastTimeout(t *testing.T) {
	for _, probe := range []string{"status", "reconcile", "missing"} {
		t.Run(probe, func(t *testing.T) { checkPendingLaunch(t, probe) })
	}
}

func checkPendingLaunch(t *testing.T, probe string) {
	t.Helper()
	s, cs := recoveryCluster(t)
	ctx := t.Context()
	poolDelivery(t, s, "https://pool.invalid", "http://reader.invalid")
	sb, err := s.Create(ctx, CreateRequest{Bootstrap: testBatch()})
	if err != nil {
		t.Fatal(err)
	}
	waitSvcRunning(t, s, sb.ID)
	if probe != "" {
		s.workers.Wait()
		s.cfg.FinalizeTimeout = 150 * time.Millisecond
	}
	deployments := cs.AppsV1().Deployments("sandboxes")
	dep, err := deployments.Get(ctx, "sbx-"+sb.ID, metav1.GetOptions{})
	if err != nil || dep.Spec.Replicas == nil || *dep.Spec.Replicas != 1 {
		t.Fatal("missing retained deployment", err)
	}
	name := dep.Spec.Template.Spec.Containers[0].EnvFrom[0].SecretRef.Name
	sec, err := cs.CoreV1().Secrets("sandboxes").Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	pod := runnerIdentity(sec.StringData)
	if pod.Binding() == "" {
		t.Fatal("missing Runner identity in Pod")
	}
	if s.currentRunner(ctx, sb.ID, pod.Binding()) {
		t.Fatal("admitted a running deployment without a live Pod and bound PVC")
	}
	readyRunnerPod(t, cs, dep)
	server := httptest.NewTLSServer(http.HandlerFunc(s.RegisterRunner))
	defer server.Close()
	pod.RootCA = base64.StdEncoding.EncodeToString(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}))
	echoLaunch(t, s, pod, server.URL)
	dep.Status.ReadyReplicas = 0
	dep, err = deployments.UpdateStatus(ctx, dep, metav1.UpdateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	cs.ClearActions()
	batch := testBatch()
	batch.Files = batch.Files[1:]
	opts := driver.StartOptions{Bootstrap: batch}
	if err := s.StartPrepared(ctx, sb.ID, opts); err != nil {
		t.Fatal(err)
	}
	for _, action := range cs.Actions() {
		if action.GetVerb() == "update" || action.GetVerb() == "patch" {
			t.Errorf("changed %s while Pod pending", action.GetResource().Resource)
		}
	}
	pending, err := s.Get(sb.ID)
	if err != nil || pending.Status == models.StatusRunning || s.currentRunner(ctx, sb.ID, pod.Binding()) {
		t.Fatal("pending Pod is not ready", err)
	}
	if status, err := s.Status(ctx, sb.ID); err != nil || status != driver.StatusPending {
		t.Fatal(status, err)
	}
	if probe != "" {
		waitForPendingDeadline(t, s, pod)
	}
	if probe == "missing" {
		checkMissingLaunch(t, s, cs, pod)
		return
	}
	dep.Status.ReadyReplicas = 1
	if _, err := deployments.UpdateStatus(ctx, dep, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	if probe != "" {
		checkRecoveredLaunch(t, s, pod, probe)
		echoLaunch(t, s, pod, server.URL)
	}
	waitSvcRunning(t, s, sb.ID)
	if !s.currentRunner(ctx, sb.ID, pod.Binding()) {
		t.Fatal("original Pod cannot register after readiness recovered")
	}
	if err := s.StartPrepared(ctx, sb.ID, opts); err != nil {
		t.Fatal(err)
	}
	echoLaunch(t, s, pod, server.URL)
	for _, action := range cs.Actions() {
		if action.GetSubresource() != "status" && (action.GetVerb() == "update" || action.GetVerb() == "patch") {
			t.Errorf("unexpected start or credential update on %s", action.GetResource().Resource)
		}
	}
}

func readyRunnerPod(t *testing.T, cs *clientfake.Clientset, dep *appsv1.Deployment) {
	t.Helper()
	ctx := t.Context()
	dep.Generation = 1
	dep.Status = appsv1.DeploymentStatus{ObservedGeneration: 1, Replicas: 1, UpdatedReplicas: 1, ReadyReplicas: 1}
	if _, err := cs.AppsV1().Deployments(dep.Namespace).Update(ctx, dep, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	claims := cs.CoreV1().PersistentVolumeClaims(dep.Namespace)
	pvc, err := claims.Get(ctx, dep.Spec.Template.Spec.Volumes[0].PersistentVolumeClaim.ClaimName, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	pvc.Spec.VolumeName, pvc.Status.Phase = "disk", corev1.ClaimBound
	pvc.Status.Capacity = pvc.Spec.Resources.Requests.DeepCopy()
	if _, err := claims.Update(ctx, pvc, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	pod := &corev1.Pod{
		ObjectMeta: dep.Spec.Template.ObjectMeta,
		Spec:       dep.Spec.Template.Spec,
		Status:     corev1.PodStatus{Phase: corev1.PodRunning, Conditions: []corev1.PodCondition{{Type: corev1.PodReady, Status: corev1.ConditionTrue}}},
	}
	pod.Namespace, pod.Name = dep.Namespace, dep.Name+"-pod"
	if _, err := cs.CoreV1().Pods(dep.Namespace).Create(ctx, pod, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
}

func checkMissingLaunch(t *testing.T, s *SandboxService, cs *clientfake.Clientset, pod link.Agent) {
	t.Helper()
	ctx := t.Context()
	deployments := cs.AppsV1().Deployments("sandboxes")
	dep, err := deployments.Get(ctx, "sbx-"+pod.Instance, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if err := deployments.Delete(ctx, dep.Name, metav1.DeleteOptions{}); err != nil {
		t.Fatal(err)
	}
	if st, err := s.Status(ctx, pod.Instance); err != nil || st != driver.StatusNotFound {
		t.Fatal("missing deployment", st, err)
	}
	if _, err := deployments.Create(ctx, dep, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	s.ReconcileOnStartup(ctx)
	row, err := s.Get(pod.Instance)
	if err != nil || row.Status != models.StatusError || s.currentRunner(ctx, pod.Instance, pod.Binding()) {
		t.Fatal("recreated name revived the missing launch", err)
	}
}

func waitForPendingDeadline(t *testing.T, s *SandboxService, pod link.Agent) {
	t.Helper()
	ctx := t.Context()
	// The original Pod stays pending until the observer releases its guard.
	time.Sleep(s.cfg.FinalizeTimeout)
	s.workers.Wait()
	s.ReconcileOnStartup(ctx)
	if st, err := s.Status(ctx, pod.Instance); err != nil || st != driver.StatusPending || s.currentRunner(ctx, pod.Instance, pod.Binding()) {
		t.Fatal("pending after observation deadline", st, err)
	}
}

func checkRecoveredLaunch(t *testing.T, s *SandboxService, pod link.Agent, probe string) {
	t.Helper()
	ctx := t.Context()
	if probe == "reconcile" {
		s.ReconcileOnStartup(ctx)
	} else if st, err := s.Status(ctx, pod.Instance); err != nil || st != driver.StatusRunning {
		t.Fatal("recovered provider", st, err)
	}
	row, err := s.Get(pod.Instance)
	if err != nil {
		t.Fatal(err)
	}
	if row.Status != models.StatusRunning || row.Error != "" {
		t.Fatalf("after %s, original launch remained %s (%s)", probe, row.Status, row.Error)
	}
	stale := pod
	stale.Generation = "former"
	if s.currentRunner(ctx, pod.Instance, stale.Binding()) {
		t.Fatal("admitted a different generation after readiness recovery")
	}
}

func echoLaunch(t *testing.T, s *SandboxService, a link.Agent, origin string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = a.Run(ctx, "wss"+origin[5:]+link.RegistrationPath, func(_ context.Context, l net.Listener) {
			c, err := l.Accept()
			if err != nil {
				return
			}
			defer func() { _ = c.Close() }()
			_ = link.ServeService(c, func(link.OpenRequest) (func(net.Conn), func(), error) {
				return func(c net.Conn) { _, _ = io.Copy(c, c) }, nil, nil
			})
		}, nil)
	}()
	for !s.RunnerOnline(t.Context(), a.Instance, a.Binding()) {
		if ctx.Err() != nil {
			t.Fatal("registration timeout")
		}
		time.Sleep(time.Millisecond)
	}
	c, err := linktest.Request(ctx, &s.runners, a.Binding(), link.Target{Service: link.Session})
	if err != nil {
		t.Fatal(err)
	}
	_ = c.SetDeadline(time.Now().Add(2 * time.Second))
	if _, err := io.WriteString(c, "ping"); err != nil {
		t.Fatal(err)
	}
	data := make([]byte, 4)
	if _, err := io.ReadFull(c, data); err != nil || string(data) != "ping" {
		t.Fatal("echo", err)
	}
	_ = c.Close()
	cancel()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("Runner did not finish")
	}
	deadline := time.Now().Add(3 * time.Second)
	for s.RunnerOnline(t.Context(), a.Instance, a.Binding()) {
		if time.Now().After(deadline) {
			t.Fatal("disconnection timeout")
		}
		time.Sleep(time.Millisecond)
	}
}
