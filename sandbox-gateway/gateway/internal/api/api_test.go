package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"sandbox-gateway/internal/config"
	"sandbox-gateway/internal/database"
	"sandbox-gateway/internal/dbtest"
	"sandbox-gateway/internal/driver"
	"sandbox-gateway/internal/driver/fake"
	"sandbox-gateway/internal/models"
	"sandbox-gateway/internal/service"
	"sandbox-gateway/internal/store"

	"github.com/gin-gonic/gin"
)

func init() { gin.SetMode(gin.TestMode) }

func testRouter(t *testing.T, apiKeys []string) (*gin.Engine, *fake.Driver, *service.SandboxService) {
	t.Helper()
	r, drv, svc, _ := testRouterWithStore(t, apiKeys)
	return r, drv, svc
}

func testRouterWithStore(t *testing.T, apiKeys []string) (*gin.Engine, *fake.Driver, *service.SandboxService, *store.Store) {
	t.Helper()
	pg, _ := dbtest.Postgres(t)
	db, err := database.Open(pg)
	if err != nil {
		t.Fatalf("db: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("sql db: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	st := store.New(db)
	drv := fake.New()
	svc := service.New(drv, st, service.Config{Pool: service.Pool{ID: "local", RunnerURL: "wss://pool.example/runner", Secret: strings.Repeat("a", 40)},
		Image:           "test-image:local",
		WorkspaceDir:    "/root/workspace",
		FinalizeTimeout: 5 * time.Second,
		Resources: config.ResourcePolicy{Defaults: config.ResourceDefaults{
			DefaultCPUCores: 2, DefaultMemoryMB: 4096, DefaultDiskGi: 25,
			MaxCPUCores: 8, MaxMemoryMB: 16384, MaxDiskGi: 500,
		}},
	})
	// Allow asynchronous writes to finish before closing the test database.
	t.Cleanup(func() { waitSettled(t, svc) })
	h := NewHandler(svc)
	cfg := config.Default()
	cfg.Docker.Profiles = map[string]config.ProfileConfig{"universal": {Image: "approved-environment"}}
	cfg.Auth.APIKeys = apiKeys
	return NewControlRouter(h, cfg), drv, svc, st
}

func TestAPIKeyAuthDisabled(t *testing.T) {
	r, _, _ := testRouter(t, nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if w.Code != 200 {
		t.Fatalf("healthz=%d", w.Code)
	}
	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/sandboxes", nil))
	if w.Code != 200 {
		t.Fatalf("list without auth (disabled)=%d body=%s", w.Code, w.Body.String())
	}
}

func TestAPIKeyAuthRequired(t *testing.T) {
	r, _, _ := testRouter(t, []string{"secret-key"})
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/sandboxes", nil))
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("want 401, got %d", w.Code)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/sandboxes", nil)
	req.Header.Set("Authorization", "Bearer secret-key")
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != 200 {
		t.Fatalf("with key=%d %s", w.Code, w.Body.String())
	}
}

func TestCreateAndRejectHostLookup(t *testing.T) {
	r, _, svc := testRouter(t, nil)
	for _, invalid := range []string{`{"config":{"bundleUrl":"http://x/b.tgz"}}`, `{"env":{"GRASP_RUNTIME_URL":"http://server.invalid"}}`} {
		denied := httptest.NewRecorder()
		r.ServeHTTP(denied, httptest.NewRequest(http.MethodPost, "/api/v1/sandboxes", bytes.NewBufferString(invalid)))
		if denied.Code != http.StatusBadRequest {
			t.Fatal("accepted direct bootstrap")
		}
	}
	body := `{"env":{"MODE":"api"},"labels":{"t":"api"}}`
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/sandboxes", bytes.NewBufferString(body)))
	if w.Code != http.StatusAccepted {
		t.Fatalf("create=%d %s", w.Code, w.Body.String())
	}
	var created map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	id, _ := created["id"].(string)
	if id == "" {
		t.Fatalf("no id: %v", created)
	}
	// Persist inject into store env.
	sb, err := svc.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	if env, err := sb.Env(); err != nil || env["MODE"] != "api" || env["SANDBOX_INJECT"] != "" {
		t.Fatalf("inject not persisted: %v, %v", env, err)
	}

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		cur, _ := svc.Get(id)
		if cur != nil && cur.Status == "running" {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}

	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/sandboxes/"+id+"/hosts/8765", nil))
	if w.Code != 404 {
		t.Fatalf("hosts exposed=%d %s", w.Code, w.Body.String())
	}
	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/sandboxes/"+id+"/hosts/12345", nil))
	if w.Code != 404 {
		t.Fatalf("hosts missing want 404 got %d %s", w.Code, w.Body.String())
	}

	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/sandboxes",
		bytes.NewBufferString(`{"resources":{"cpuCores":99}}`)))
	if w.Code != 400 {
		t.Fatalf("over-limit want 400 got %d %s", w.Code, w.Body.String())
	}

	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/sandboxes/does-not-exist", nil))
	if w.Code != 404 {
		t.Fatalf("get missing want 404 got %d", w.Code)
	}
}

func TestBearerToken(t *testing.T) {
	if bearerToken("Bearer abc") != "abc" {
		t.Fatal("Bearer abc")
	}
	if bearerToken("bearer xyz") != "xyz" {
		t.Fatal("case insensitive")
	}
	if bearerToken("Token x") != "" {
		t.Fatal("non-bearer")
	}
}

// waitSettled blocks until no sandbox is still provisioning, so TempDir
// cleanup does not race a sqlite writer. Registered after drv.Close, so it
// runs first (cleanups are LIFO): settle, close the driver, close sqlite, then
// remove the temp dir.
func waitSettled(t *testing.T, svc *service.SandboxService) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		list, err := svc.List(service.ListFilter{})
		if err != nil {
			t.Errorf("list during cleanup: %v", err)
			return
		}
		if !provisioning(list) {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Errorf("sandboxes still provisioning at cleanup")
}

func provisioning(list []models.Sandbox) bool {
	for _, sb := range list {
		switch sb.Status {
		case models.StatusCreating, models.StatusPulling:
			return true
		}
	}
	return false
}

func waitRunning(t *testing.T, svc *service.SandboxService, id string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		cur, _ := svc.Get(id)
		if cur != nil && cur.Status == "running" {
			return
		}
		time.Sleep(30 * time.Millisecond)
	}
	t.Fatalf("sandbox %s did not become running", id)
}

func createSandbox(t *testing.T, r *gin.Engine) string {
	t.Helper()
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/sandboxes",
		bytes.NewBufferString(`{"labels":{"t":"1"}}`)))
	if w.Code != http.StatusAccepted {
		t.Fatalf("create=%d %s", w.Code, w.Body.String())
	}
	var created map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	id, _ := created["id"].(string)
	if id == "" {
		t.Fatalf("no id: %v", created)
	}
	return id
}

func TestCreateBadJSON(t *testing.T) {
	r, _, _ := testRouter(t, nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/sandboxes",
		bytes.NewBufferString(`{not-json`)))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("want 400, got %d %s", w.Code, w.Body.String())
	}
}

func TestListLabelFilter(t *testing.T) {
	r, _, svc := testRouter(t, nil)
	body := `{"labels":{"owner":"team-a","env":"prod"}}`
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/sandboxes", bytes.NewBufferString(body)))
	if w.Code != http.StatusAccepted {
		t.Fatalf("create=%d %s", w.Code, w.Body.String())
	}
	var created map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	id, _ := created["id"].(string)
	waitRunning(t, svc, id)

	// second sandbox with different labels. Wait for it: Create returns 202
	// before the background provision stops writing sqlite.
	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/sandboxes",
		bytes.NewBufferString(`{"labels":{"owner":"team-b","env":"prod"}}`)))
	if w.Code != http.StatusAccepted {
		t.Fatalf("create2=%d %s", w.Code, w.Body.String())
	}
	var created2 map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &created2); err != nil {
		t.Fatal(err)
	}
	id2, _ := created2["id"].(string)
	if id2 == "" {
		t.Fatalf("no second id: %v", created2)
	}
	waitRunning(t, svc, id2)

	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/sandboxes?label=owner:team-a", nil))
	if w.Code != 200 {
		t.Fatalf("list filter=%d %s", w.Code, w.Body.String())
	}
	var listResp map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &listResp); err != nil {
		t.Fatal(err)
	}
	sandboxes, _ := listResp["sandboxes"].([]any)
	if len(sandboxes) != 1 {
		t.Fatalf("want 1 sandbox, got %v", listResp)
	}
	item, _ := sandboxes[0].(map[string]any)
	if item["id"] != id {
		t.Fatalf("want id %s got %v", id, item["id"])
	}

	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/sandboxes?label=owner:team-a&label=env:prod", nil))
	if w.Code != 200 {
		t.Fatalf("list AND=%d %s", w.Code, w.Body.String())
	}

	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/sandboxes?label=bad", nil))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("bad label want 400 got %d %s", w.Code, w.Body.String())
	}
}

func TestLifecycleStartStopDestroyStatusList(t *testing.T) {
	r, _, svc := testRouter(t, nil)
	id := createSandbox(t, r)
	waitRunning(t, svc, id)

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/sandboxes", nil))
	if w.Code != 200 {
		t.Fatalf("list=%d %s", w.Code, w.Body.String())
	}
	var listResp map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &listResp); err != nil {
		t.Fatal(err)
	}
	sandboxes, _ := listResp["sandboxes"].([]any)
	if len(sandboxes) < 1 {
		t.Fatalf("list empty: %v", listResp)
	}

	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/sandboxes/"+id+"/status", nil))
	if w.Code != 200 {
		t.Fatalf("status=%d %s", w.Code, w.Body.String())
	}

	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/sandboxes/"+id+"/stop", nil))
	if w.Code != 200 {
		t.Fatalf("stop=%d %s", w.Code, w.Body.String())
	}
	sb, _ := svc.Get(id)
	if sb.Status != "stopped" {
		t.Fatalf("status after stop=%s", sb.Status)
	}

	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/sandboxes/"+id+"/start", nil))
	if w.Code != 200 {
		t.Fatalf("start=%d %s", w.Code, w.Body.String())
	}
	waitRunning(t, svc, id)

	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodDelete, "/api/v1/sandboxes/"+id, nil))
	if w.Code != 200 {
		t.Fatalf("destroy=%d %s", w.Code, w.Body.String())
	}
	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/sandboxes/"+id, nil))
	if w.Code != 404 {
		t.Fatalf("get after destroy want 404 got %d", w.Code)
	}
}

func TestReinstallAccepted(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		preserve   bool
	}{
		{"keep volumes", `{"preserveData":true}`, true},
		{"wipe volumes", `{"preserveData":false}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, drv, svc := testRouter(t, nil)
			id := createSandbox(t, r)
			waitRunning(t, svc, id)
			w := httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/sandboxes/"+id+"/reinstall", bytes.NewBufferString(tc.body)))
			var body map[string]any
			if w.Code != http.StatusAccepted || json.Unmarshal(w.Body.Bytes(), &body) != nil ||
				body["status"] != "reinstalling" || body["preserveData"] != tc.preserve {
				t.Fatalf("reinstall: %d %s", w.Code, w.Body.String())
			}
			waitRunning(t, svc, id)
			if spec, preserve, called := drv.LastReinstall(); !called || spec.ID != id || preserve != tc.preserve {
				t.Fatalf("driver reinstall called=%t preserveData=%t, want %t", called, preserve, tc.preserve)
			}
		})
	}
}

func TestReinstallRequiresExplicitStorageChoice(t *testing.T) {
	r, drv, svc := testRouter(t, nil)
	id := createSandbox(t, r)
	waitRunning(t, svc, id)
	for _, body := range []string{
		"", " ", "null", "{}", `{"preserveData":null}`, `{"preserveData":1}`, `{"preserveData":"false"}`,
		`{"preserveData":false`, `{"preserveData":false}{}`, `{"preserveData":false,"preserveData":true}`,
		`{"preserveData":true,"unknown":"private-value"}`,
		`{"PreserveData":true}`, `{"preserveData":false}` + strings.Repeat(" ", 1024),
	} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/sandboxes/"+id+"/reinstall", bytes.NewBufferString(body)))
		if w.Code != http.StatusBadRequest || bytes.Contains(w.Body.Bytes(), []byte("private-value")) {
			t.Fatalf("reinstall with %q: %d %s", body, w.Code, w.Body.String())
		}
	}
	if _, _, called := drv.LastReinstall(); called {
		t.Fatal("invalid storage choice reached the reinstall driver")
	}
	if sb, err := svc.Get(id); err != nil || sb.Status != models.StatusRunning {
		t.Fatalf("invalid reinstall changed the running sandbox: %v", err)
	}

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/sandboxes/missing/reinstall",
		bytes.NewBufferString(`{"preserveData":true}`)))
	if w.Code != http.StatusNotFound {
		t.Fatalf("missing reinstall want 404 got %d", w.Code)
	}
}

func TestLifecycleNotFound(t *testing.T) {
	r, _, _ := testRouter(t, nil)
	for _, tc := range []struct {
		method, path string
	}{
		{http.MethodPost, "/api/v1/sandboxes/nope/start"},
		{http.MethodPost, "/api/v1/sandboxes/nope/stop"},
		{http.MethodGet, "/api/v1/sandboxes/nope/status"},
		{http.MethodGet, "/api/v1/sandboxes/nope/hosts/8765"},
		{http.MethodGet, "/api/v1/sandboxes/nope/logs"},
		{http.MethodGet, "/api/v1/sandboxes/nope/exit"},
	} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, nil))
		if w.Code != 404 {
			t.Fatalf("%s %s want 404 got %d %s", tc.method, tc.path, w.Code, w.Body.String())
		}
	}
}

func TestDeleteMissingSandboxIsIdempotent(t *testing.T) {
	r, _, _ := testRouter(t, nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodDelete, "/api/v1/sandboxes/nope", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("delete missing: %d %s", w.Code, w.Body.String())
	}
}

func TestSandboxLogsEndpoint(t *testing.T) {
	r, drv, svc := testRouter(t, nil)
	id := createSandbox(t, r)
	waitRunning(t, svc, id)
	drv.SetLogs(id, "[boot] sandbox started\n")

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/sandboxes/"+id+"/logs?tail=100", nil))
	if w.Code != 200 {
		t.Fatalf("logs=%d %s", w.Code, w.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["content"] != "[boot] sandbox started\n" {
		t.Fatalf("content=%v", body["content"])
	}

	// Successful empty content.
	drv.SetLogs(id, "")
	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/sandboxes/"+id+"/logs", nil))
	if w.Code != 200 {
		t.Fatalf("empty logs=%d %s", w.Code, w.Body.String())
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["content"] != "" {
		t.Fatalf("want empty content, got %v", body["content"])
	}

	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/sandboxes/"+id+"/logs?tail=abc", nil))
	if w.Code != 400 {
		t.Fatalf("bad tail want 400 got %d", w.Code)
	}
}

func TestSandboxExitEndpoint(t *testing.T) {
	r, drv, svc := testRouter(t, nil)
	id := createSandbox(t, r)
	waitRunning(t, svc, id)

	get := func() map[string]any {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/sandboxes/"+id+"/exit", nil))
		if w.Code != 200 {
			t.Fatalf("exit=%d %s", w.Code, w.Body.String())
		}
		var body map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		return body
	}
	if body := get(); body["exit"] != nil {
		t.Fatalf("never exited: %v", body)
	}
	drv.SetExit(id, &driver.ExitInfo{Reason: "OOMKilled", ExitCode: 137, OOMKilled: true, MemoryMB: 8192})
	e, _ := get()["exit"].(map[string]any)
	if e["reason"] != "OOMKilled" || e["oomKilled"] != true || e["memoryMB"] != float64(8192) {
		t.Fatalf("exit=%v", e)
	}
}

func TestE2BTemplateErrorsAreClientFaults(t *testing.T) {
	policy := config.ResourcePolicy{Templates: map[string]config.E2BTemplateConfig{
		"standard": {TemplateID: "tpl", CPUCores: 2, MemoryMB: 3072, DiskGi: 20},
	}}
	for _, tc := range []struct {
		image  string
		memory int64
	}{{"missing", 0}, {"standard", -1}, {"standard", 8192}} {
		_, _, _, err := policy.Resolve(tc.image, 0, tc.memory, 0)
		if err == nil || !isClientResourceError(err) {
			t.Fatalf("%s/%d must be a client fault: %v", tc.image, tc.memory, err)
		}
	}
}

func TestControlRejectsDataPlane(t *testing.T) {
	router, _, _ := testRouter(t, nil)
	for _, path := range []string{"/api/v2/info", "/api/v2/connect", "/api/v1/sandboxes/id/ports/5173", "/api/v1/sandboxes/id/hosts/5173"} {
		for _, method := range []string{"GET", "POST"} {
			w := httptest.NewRecorder()
			router.ServeHTTP(w, httptest.NewRequest(method, path, nil))
			if w.Code != 404 {
				t.Fatalf("unexpected %s %s: %d", method, path, w.Code)
			}
		}
	}
}

func TestInvalidLabelDoesNotPoisonReservations(t *testing.T) {
	// Invalid input must be rejected before pool assignment or database access.
	drv := fake.New()
	h := NewHandler(service.New(drv, store.New(nil), service.Config{}))
	for _, tc := range []struct {
		name   string
		handle gin.HandlerFunc
		body   string
	}{
		{"label key", h.Create, `{"labels":{"a\u0000b":"value"}}`},
		{"label value", h.Create, `{"labels":{"grasp.managed":"server","grasp.name":"job","extra":"a\u0000b"}}`},
		{"gateway label before pool assignment", h.Create, `{"labels":{"grasp.gateway.id":"local\u0000"}}`},
		{"owner before driver override", h.Create, `{"labels":{"grasp.gateway.owner":"owner\u0000"}}`},
		{"create installation", h.Create, `{"labels":{"grasp.managed":"srv\u0000","grasp.name":"job"}}`},
		{"create name", h.Create, `{"labels":{"grasp.managed":"server","grasp.name":"\u0000job"}}`},
		{"close installation", h.CloseReservation, `{"installation":"srv\u0000","name":"job"}`},
		{"close name", h.CloseReservation, `{"installation":"server","name":"\u0000job"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(tc.body))
			tc.handle(c)
			var result map[string]string
			if w.Code != http.StatusBadRequest || json.Unmarshal(w.Body.Bytes(), &result) != nil ||
				result["error"] != store.ErrInvalidLabel.Error() {
				t.Fatalf("got %d %s, want 400 for invalid label", w.Code, w.Body)
			}
		})
	}
	if drv.LastCreate() != nil {
		t.Fatal("invalid labels reached the driver")
	}

	t.Run("literal escape", func(t *testing.T) {
		var body createSandboxBody
		if err := json.Unmarshal([]byte(`{"labels":{"a\\u0000b":"x\\u0000y"}}`), &body); err != nil {
			t.Fatal(err)
		}
		labels := body.serviceRequest().Labels
		if err := store.ValidateLabels(labels); err != nil || labels[`a\u0000b`] != `x\u0000y` {
			t.Fatalf("literal escape changed or rejected: %q, %v", labels, err)
		}
	})
}

func TestCloseReservationSerializesWithAdmission(t *testing.T) {
	r, _, svc := testRouter(t, nil)
	post := func(path, body string, want int) string {
		t.Helper()
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/"+path, strings.NewReader(body)))
		if w.Code != want {
			t.Fatalf("%s: got %d, want %d: %s", path, w.Code, want, w.Body)
		}
		return w.Body.String()
	}
	const closePath = "reservations/close"
	const reservation = `{"installation":"server","name":"r1"}`
	const create = `{"labels":{"grasp.managed":"server","grasp.name":"r1"}}`
	post(closePath, "{}", http.StatusBadRequest)
	for range 2 {
		if body := post(closePath, reservation, http.StatusOK); !strings.Contains(body, `"closed":true`) {
			t.Fatal(body)
		}
	}
	post("sandboxes", create, http.StatusConflict)
	attempt := strings.Replace(create, "server", "peer", 1)
	post("sandboxes", attempt, http.StatusAccepted)
	post("sandboxes", attempt, http.StatusConflict)
	if body := post(closePath, strings.Replace(reservation, "server", "peer", 1), http.StatusOK); !strings.Contains(body, `"closed":false`) {
		t.Fatal(body)
	}
	rows, err := svc.List(service.ListFilter{})
	if err != nil || len(rows) != 1 {
		t.Fatal(len(rows), err)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodDelete, "/api/v1/sandboxes/"+rows[0].ID, nil))
	if w.Code != http.StatusOK {
		t.Fatalf("delete=%d body=%s", w.Code, w.Body)
	}
	post("sandboxes", attempt, http.StatusConflict)
	post("sandboxes", strings.Replace(attempt, "r1", "r2", 1), http.StatusAccepted)
	post("sandboxes", attempt, http.StatusConflict)
}
