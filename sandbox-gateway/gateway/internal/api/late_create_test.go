package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"sandbox-gateway/internal/config"
	"sandbox-gateway/internal/driver"
	k8sdriver "sandbox-gateway/internal/driver/kubernetes"
	"sandbox-gateway/internal/models"
	"sandbox-gateway/internal/service"

	"github.com/gin-gonic/gin"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
	ktesting "k8s.io/client-go/testing"
)

// Return a control router whose only Deployment request times out, plus the
// delayed API server commit. No background sweep is needed to answer a poll.
func lateCreateRouter(t *testing.T) (*gin.Engine, *service.SandboxService, func() error) {
	t.Helper()
	return delayedRouter(t, 0)
}

type slowKubernetes struct {
	*k8sdriver.Driver
	delay time.Duration
}

func (d slowKubernetes) ObserveCreate(ctx context.Context, spec driver.Spec) (*driver.Handle, error) {
	if d.delay > 0 {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(d.delay):
		}
	}
	return d.Driver.ObserveCreate(ctx, spec)
}

func delayedRouter(t *testing.T, delay time.Duration) (*gin.Engine, *service.SandboxService, func() error) {
	t.Helper()
	_, _, _, st := testRouterWithStore(t, nil)
	cs := fake.NewSimpleClientset(&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "sandboxes", UID: "A"}})
	d := k8sdriver.NewFromClient(cs, k8sdriver.Options{Namespace: "sandboxes", InstallationID: "first"})
	pool := service.Pool{ID: "local", Secret: strings.Repeat("a", 40), RunnerURL: "wss://pool.example/runner", Target: d.Target()}
	if err := pool.ValidateStore(t.Context(), st); err != nil {
		t.Fatal(err)
	}
	s := service.New(slowKubernetes{d, delay}, st, service.Config{Pool: pool, Image: "test-image:local", FinalizeTimeout: time.Minute,
		Resources: config.ResourcePolicy{Defaults: config.ResourceDefaults{DefaultCPUCores: 2, DefaultMemoryMB: 4096, DefaultDiskGi: 25}}})
	ready := make(chan *appsv1.Deployment, 1)
	cs.PrependReactor("create", "deployments", func(a ktesting.Action) (bool, runtime.Object, error) {
		dep := a.(ktesting.CreateAction).GetObject().(*appsv1.Deployment).DeepCopy()
		dep.Status.ReadyReplicas = 1
		ready <- dep
		return true, nil, context.DeadlineExceeded
	})
	commit := func() error {
		select {
		case dep := <-ready:
			return cs.Tracker().Create(appsv1.SchemeGroupVersion.WithResource("deployments"), dep, "sandboxes")
		case <-time.After(time.Second):
			return context.DeadlineExceeded
		}
	}
	return NewControlRouter(NewHandler(s), config.Default()), s, commit
}

func TestHTTPPollTracksLateDeployment(t *testing.T) {
	for _, mode := range []string{"before-poll", "after-poll", "cancelled"} {
		t.Run(mode, func(t *testing.T) {
			router, s, commit := lateCreateRouter(t)
			id := createSandbox(t, router)
			if err := s.Drain(t.Context()); err != nil {
				t.Fatal(err)
			}
			request := func(method string, code int, status string) {
				t.Helper()
				w := httptest.NewRecorder()
				router.ServeHTTP(w, httptest.NewRequest(method, "/api/v1/sandboxes/"+id, nil))
				var body struct{ Status, RuntimeBinding string }
				if w.Code != code || json.Unmarshal(w.Body.Bytes(), &body) != nil || body.Status != status || (status == models.StatusRunning && body.RuntimeBinding == "") {
					t.Fatalf("expected %d %s, got %d %s", code, status, w.Code, body.Status)
				}
			}
			if mode != "before-poll" {
				request(http.MethodGet, http.StatusOK, models.StatusCreating)
			}
			if mode == "cancelled" {
				request(http.MethodDelete, http.StatusServiceUnavailable, "")
			}
			if err := commit(); err != nil {
				t.Fatal(err)
			}
			if mode == "cancelled" {
				request(http.MethodGet, http.StatusOK, models.StatusDeleting)
				s.ReconcileOnStartup(t.Context())
				request(http.MethodGet, http.StatusNotFound, "")
				return
			}
			request(http.MethodGet, http.StatusOK, models.StatusRunning)
		})
	}
}

func TestHTTPPollSurvivesSlowObservation(t *testing.T) {
	router, svc, commit := delayedRouter(t, 2500*time.Millisecond)
	id := createSandbox(t, router)
	if err := svc.Drain(t.Context()); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/sandboxes/"+id, nil))
	var body struct{ Status string }
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &body) != nil || body.Status != models.StatusCreating {
		t.Fatalf("slow probe lost persisted state: HTTP %d, status %q", w.Code, body.Status)
	}
	if err := commit(); err != nil {
		t.Fatal(err)
	}
	svc.ReconcileOnStartup(t.Context())
	if row, err := svc.Get(id); err != nil || row.Status != models.StatusRunning {
		t.Fatal("could not confirm the deployment on a longer background probe", err)
	}
}
