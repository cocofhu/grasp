package api

import (
	"context"
	"encoding/json"
	"fmt"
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

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
	ktesting "k8s.io/client-go/testing"
)

func TestHTTPInterruptedColdRestore(t *testing.T) {
	checkColdInputs(t, false)
}

func TestHTTPRejectedColdRestore(t *testing.T) {
	checkColdInputs(t, true)
}

func archivedHTTP(t *testing.T) (*fake.Clientset, *service.SandboxService, *models.Sandbox, func(time.Duration) *service.SandboxService) {
	t.Helper()
	ctx := t.Context()
	_, _, _, st := testRouterWithStore(t, nil)
	cs := fake.NewSimpleClientset(&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "sandboxes", UID: "A"}})
	d := k8sdriver.NewFromClient(cs, k8sdriver.Options{Namespace: "sandboxes", InstallationID: "first"})
	pool := service.Pool{ID: "local", Secret: strings.Repeat("a", 40), RunnerURL: "wss://pool.example/runner", Target: d.Target()}
	if err := pool.ValidateStore(ctx, st); err != nil {
		t.Fatal(err)
	}
	delivery, _ := service.NewDelivery("https://pool.invalid", "https://source.invalid")
	cfg := service.Config{Delivery: delivery, Pool: pool, Image: "test-image:local", FinalizeTimeout: time.Minute,
		Resources: config.ResourcePolicy{Defaults: config.ResourceDefaults{DefaultCPUCores: 2, DefaultMemoryMB: 4096, DefaultDiskGi: 25}}}
	cs.PrependReactor("create", "deployments", func(a ktesting.Action) (bool, runtime.Object, error) {
		a.(ktesting.CreateAction).GetObject().(*appsv1.Deployment).Status.ReadyReplicas = 1
		return false, nil, nil
	})
	s := service.New(d, st, cfg)
	sb := createWithBatch(t, s)
	waitRunning(t, s, sb.ID)
	ticket, ok, err := s.PrepareFileStop(ctx, sb.ID)
	if err != nil || !ok {
		t.Fatal(err)
	}
	if err := s.ConfirmFileStop(ctx, sb.ID, 1, ticket); err != nil {
		t.Fatal(err)
	}
	return cs, s, sb, func(window time.Duration) *service.SandboxService {
		cfg.FinalizeTimeout = window
		return service.New(d, st, cfg)
	}
}

func createWithBatch(t *testing.T, s *service.SandboxService) *models.Sandbox {
	t.Helper()
	router := NewControlRouter(NewHandler(s), config.Default())
	create := func(body string, code int) sandboxDTO {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/sandboxes", strings.NewReader(body)))
		if w.Code != code {
			t.Fatalf("default image creation: got %d, want %d", w.Code, code)
		}
		var dto sandboxDTO
		if err := json.Unmarshal(w.Body.Bytes(), &dto); err != nil {
			t.Fatal(err)
		}
		return dto
	}
	create("{}", http.StatusBadRequest)
	dto := create(freshBatchJSON(), http.StatusAccepted)
	sb, err := s.Get(dto.ID)
	if err != nil {
		t.Fatal(err)
	}
	return sb
}

func TestHTTPReadyOnFirstColdRetry(t *testing.T) {
	ctx := t.Context()
	cs, s, sb, replica := archivedHTTP(t)
	var late *appsv1.Deployment
	cs.PrependReactor("create", "deployments", func(a ktesting.Action) (bool, runtime.Object, error) {
		late = a.(ktesting.CreateAction).GetObject().(*appsv1.Deployment).DeepCopy()
		late.Status.ReadyReplicas = 1
		return true, nil, context.DeadlineExceeded
	})
	if err := s.StartPrepared(ctx, sb.ID, freshBatch(t)); err != nil {
		t.Fatal(err)
	}
	if err := s.Drain(ctx); err != nil || late == nil {
		t.Fatal("missing delayed request", err)
	}
	before, err := replica(time.Nanosecond).Poll(ctx, sb.ID)
	if err != nil || before.Status != models.StatusError {
		t.Fatal("restore did not expire", err)
	}
	if err := cs.Tracker().Create(appsv1.SchemeGroupVersion.WithResource("deployments"), late, "sandboxes"); err != nil {
		t.Fatal(err)
	}
	cs.ClearActions()
	peer := replica(time.Minute)
	router := NewControlRouter(NewHandler(peer), config.Default())
	w := httptest.NewRecorder()
	body := strings.NewReader(freshBatchJSON())
	router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/sandboxes/"+sb.ID+"/start", body))
	if w.Code != http.StatusOK {
		t.Fatalf("ready retry returned %d", w.Code)
	}
	// Read without Poll so an extra reconcile cannot conceal a lost commit.
	row, err := s.Get(sb.ID)
	if err != nil || row.Status != models.StatusRunning || row.WorkloadReleased || row.EnvJSON != before.EnvJSON {
		t.Fatal("existing binding was not confirmed", err)
	}
	for _, a := range cs.Actions() {
		if a.GetVerb() != "get" {
			t.Fatal("ready deployment was modified", a.GetVerb())
		}
	}
	if _, active, err := peer.PrepareFileStop(ctx, sb.ID); err != nil || !active {
		t.Fatal("failed to reacquire the lifecycle guard", err)
	}
}

func freshBatch(t *testing.T) driver.StartOptions {
	t.Helper()
	var opts driver.StartOptions
	if err := json.Unmarshal([]byte(freshBatchJSON()), &opts); err != nil {
		t.Fatal(err)
	}
	return opts
}

func freshBatchJSON() string {
	return fmt.Sprintf(`{"bootstrap":{"grant":"1.test","token":"fresh-authorization","until":%q,"files":[{"role":"git","sha256":%q,"size":7},{"role":"runtime","sha256":%q,"size":6}]}}`, time.Now().UTC().Add(time.Minute).Format(time.RFC3339), strings.Repeat("a", 64), strings.Repeat("b", 64))
}

func checkColdInputs(t *testing.T, rejected bool) {
	t.Helper()
	ctx := t.Context()
	cs, s, sb, replica := archivedHTTP(t)
	var late *corev1.Secret
	if rejected {
		once := true
		cs.PrependReactor("create", "deployments", func(a ktesting.Action) (bool, runtime.Object, error) {
			if once {
				once = false
				return true, nil, apierrors.NewBadRequest("admission denied")
			}
			return false, nil, nil
		})
	} else {
		cs.PrependReactor("create", "secrets", func(a ktesting.Action) (bool, runtime.Object, error) {
			if late != nil {
				return false, nil, nil
			}
			late = a.(ktesting.CreateAction).GetObject().(*corev1.Secret).DeepCopy()
			return true, nil, context.DeadlineExceeded
		})
	}
	if err := s.StartPrepared(ctx, sb.ID, freshBatch(t)); err != nil {
		t.Fatal(err)
	}
	if err := s.Drain(ctx); err != nil || (!rejected && late == nil) {
		t.Fatal(err)
	}
	peer := replica(time.Minute)
	router := NewControlRouter(NewHandler(peer), config.Default())
	request := func(action, body string, code int, part string) {
		t.Helper()
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/sandboxes/"+sb.ID+"/"+action, strings.NewReader(body)))
		if w.Code != code || !strings.Contains(w.Body.String(), part) || strings.Contains(w.Body.String(), "old.invalid") {
			_ = peer.Drain(ctx)
			t.Fatalf("%s expected %d %s, got %d", action, code, part, w.Code)
		}
	}
	fresh := freshBatchJSON()
	if !rejected {
		request("start", fresh, http.StatusServiceUnavailable, "restore_pending")
		if err := cs.Tracker().Create(corev1.SchemeGroupVersion.WithResource("secrets"), late, "sandboxes"); err != nil {
			t.Fatal(err)
		}
	}
	if row, err := peer.Poll(ctx, sb.ID); err != nil || row.Status != models.StatusError {
		t.Fatal("restore not retryable", err)
	}
	if !rejected {
		request("reinstall", `{"preserveData":true}`, http.StatusBadRequest, "/start")
	}
	cs.ClearActions()
	request("start", "{}", http.StatusBadRequest, "fresh runtime")
	for _, a := range cs.Actions() {
		if a.GetVerb() != "get" {
			t.Fatal("empty retry modified Kubernetes", a.GetVerb())
		}
	}
	request("start", fresh, http.StatusOK, "starting")
	if err := peer.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	row, err := peer.Poll(ctx, sb.ID)
	if err != nil || row.Status != models.StatusRunning || row.WorkloadReleased {
		t.Fatal("restore failed", err)
	}
	sec, err := cs.CoreV1().Secrets("sandboxes").Get(ctx, "sbx-"+sb.ID+"-env", metav1.GetOptions{})
	if err != nil || !strings.HasPrefix(sec.StringData["GRASP_RUNTIME_URL"], "https://pool.invalid/bootstrap/") || !strings.HasPrefix(sec.StringData["SANDBOX_INJECT_HEADERS"], "Authorization: Bearer ") {
		t.Fatal("stale bootstrap configuration", err)
	}
}
