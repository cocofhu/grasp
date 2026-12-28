package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"sandbox-gateway/internal/config"
	"sandbox-gateway/internal/driver"
	"sandbox-gateway/internal/models"
	"sandbox-gateway/internal/service"
	"sandbox-gateway/internal/store"
)

func TestStartRejectsMalformedOrOversizedPreparation(t *testing.T) {
	r, _, _ := testRouter(t, nil)
	for _, body := range []string{"{", `{"runtimeUrl":"http://server"}`, `{"restoreEnv":{"TOKEN":1}}`, `{"replaceEnvKeys":"TOKEN"}`, `{"bootstrapScript":"` + strings.Repeat("x", 256<<10) + `"}`} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/sandboxes/resident/start", bytes.NewBufferString(body)))
		if w.Code != http.StatusBadRequest {
			t.Fatalf("bad preparation returned %d: %s", w.Code, w.Body.String())
		}
	}
}

func TestColdStartAPIRefreshesEnvironmentAndExposesOnlyKeysAndOriginalWorkspace(t *testing.T) {
	r, drv, svc := testRouter(t, nil)
	request := func(method, path, body string, status int) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(method, path, bytes.NewBufferString(body)))
		if w.Code != status {
			t.Fatalf("%s %s returned %d: %s", method, path, w.Code, w.Body.String())
		}
		return w
	}
	decode := func(w *httptest.ResponseRecorder, keys []string) sandboxDTO {
		t.Helper()
		var dto sandboxDTO
		if err := json.Unmarshal(w.Body.Bytes(), &dto); err != nil {
			t.Fatal(err)
		}
		if dto.WorkspaceDir != "/original/workspace" || !reflect.DeepEqual(dto.EnvKeys, keys) {
			t.Fatalf("wrong restore metadata: %+v", dto)
		}
		for _, secret := range []string{"old-credential", "ssh-credential", "new-credential", "fresh-config-grant"} {
			if strings.Contains(w.Body.String(), secret) {
				t.Fatal("sandbox metadata disclosed environment values")
			}
		}
		return dto
	}
	w := request(http.MethodPost, "/api/v1/sandboxes",
		`{"workspaceDir":"/original/workspace","env":{"OLD_TOKEN":"old-credential","SSH_KEY":"ssh-credential"}}`, http.StatusAccepted)
	created := decode(w, []string{"OLD_TOKEN", "SSH_KEY"})
	waitRunning(t, svc, created.ID)
	path := "/api/v1/sandboxes/" + created.ID
	decode(request(http.MethodGet, path, "", http.StatusOK), []string{"OLD_TOKEN", "SSH_KEY"})
	request(http.MethodPost, path+"/stop", `{"backupKeep":1}`, http.StatusOK)
	request(http.MethodPost, path+"/start", `{"replaceEnvKeys":["OLD_TOKEN"],"restoreEnv":{"NEW_TOKEN":"new-credential","PROJECT_INPUT":"fresh-config-grant"}}`, http.StatusOK)
	waitRunning(t, svc, created.ID)
	decode(request(http.MethodGet, path, "", http.StatusOK), []string{"NEW_TOKEN", "PROJECT_INPUT", "SSH_KEY"})
	spec := drv.LastCreate()
	if spec.Env["NEW_TOKEN"] != "new-credential" || spec.Env["SSH_KEY"] != "ssh-credential" || spec.Env["PROJECT_INPUT"] != "fresh-config-grant" || spec.Env["OLD_TOKEN"] != "" || spec.WorkspaceDir != "/original/workspace" {
		t.Fatal("HTTP resume inputs did not reach the recreated workload")
	}
	// List uses the same safe restore metadata rather than returning Env itself.
	w = request(http.MethodGet, "/api/v1/sandboxes", "", http.StatusOK)
	var list struct {
		Sandboxes []json.RawMessage `json:"sandboxes"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil || len(list.Sandboxes) != 1 {
		t.Fatalf("unexpected list: %s %v", w.Body.String(), err)
	}
	w.Body.Reset()
	_, _ = w.Body.Write(list.Sandboxes[0])
	decode(w, []string{"NEW_TOKEN", "PROJECT_INPUT", "SSH_KEY"})
	if status, err := drv.Status(t.Context(), created.ID); err != nil || status != driver.StatusRunning {
		t.Fatalf("restored workload is unavailable: %s %v", status, err)
	}
}

func TestStopRejectsInvalidRetentionBeforeChangingSandbox(t *testing.T) {
	r, _, svc := testRouter(t, nil)
	id := createSandbox(t, r)
	waitRunning(t, svc, id)
	for _, body := range []string{"{", `{"backupKeep":0}`, `{"backupKeep":-1}`, `{"backupKeep":"five"}`, `{"padding":"` + strings.Repeat("x", 1024) + `"}`} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/sandboxes/"+id+"/stop", bytes.NewBufferString(body)))
		if w.Code != http.StatusBadRequest {
			t.Fatalf("invalid stop returned %d: %s", w.Code, w.Body.String())
		}
		if sb, err := svc.Get(id); err != nil || sb.Status != "running" {
			t.Fatalf("invalid request changed sandbox: %+v %v", sb, err)
		}
	}
}

func TestCreateRejectsAmbiguousWorkspaceBeforeProvisioning(t *testing.T) {
	r, drv, svc := testRouter(t, nil)
	for _, body := range []string{
		`{"workspaceDir":"/"}`, `{"workspaceDir":"////"}`, `{"workspaceDir":"relative"}`, `{"workspaceDir":"/./project"}`,
		`{"workspaceDir":"/project/.."}`, `{"workspaceDir":"/p/../other"}`,
		`{"workspaceDir":"/p\u0000"}`, `{"env":{"WORKSPACE_DIR":"../p"}}`,
	} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/sandboxes", bytes.NewBufferString(body)))
		if w.Code != http.StatusBadRequest {
			t.Fatalf("create %s returned %d", body, w.Code)
		}
	}
	if rows, err := svc.List(service.ListFilter{}); err != nil || len(rows) > 0 || drv.LastCreate() != nil {
		t.Fatalf("rejected creation left state: %d rows, %v", len(rows), err)
	}
}

func TestGetAndListRejectMissingSpecWithoutUsingEnvironment(t *testing.T) {
	r, drv, svc, st := testRouterWithStore(t, nil)
	id := createSandbox(t, r)
	waitRunning(t, svc, id)
	row, err := svc.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	row.SpecJSON = ""
	row.SetEnv(map[string]string{"WORKSPACE_DIR": "/private-directory"})
	if err := st.Save(t.Context(), row); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/api/v1/sandboxes/" + id, "/api/v1/sandboxes"} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != http.StatusInternalServerError || strings.Contains(w.Body.String(), "/private-directory") {
			t.Fatalf("unexpected metadata response %d %s", w.Code, w.Body.String())
		}
	}
	if status, _ := drv.Status(t.Context(), id); status != driver.StatusRunning {
		t.Fatalf("read changed the live workload: %s", status)
	}
}

func TestCorruptRecoveryMetadataRejectsReadsAndLifecycleChanges(t *testing.T) {
	for _, tc := range []struct {
		name    string
		corrupt func(*models.Sandbox)
	}{
		{"truncated spec", func(sb *models.Sandbox) { sb.SpecJSON = `{"Config":{"Headers":"private-value"` }},
		{"mismatched workspace", func(sb *models.Sandbox) { sb.SetEnv(map[string]string{"WORKSPACE_DIR": "/private-value"}) }},
		{"null environment entry", func(sb *models.Sandbox) { sb.EnvJSON = `{"TOKEN":"private-value","OTHER":null}` }},
		{"invalid label type", func(sb *models.Sandbox) { sb.LabelsJSON = `{"t":"1","label":["private-value"]}` }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, drv, svc, st := testRouterWithStore(t, nil)
			id := createSandbox(t, r)
			waitRunning(t, svc, id)
			row, err := svc.Get(id)
			if err != nil {
				t.Fatal(err)
			}
			tc.corrupt(row)
			if err := st.Save(t.Context(), row); err != nil {
				t.Fatal(err)
			}
			// A newer matching row must not be returned as a partial list.
			other := createSandbox(t, r)
			waitRunning(t, svc, other)
			const list = "/api/v1/sandboxes"
			path := list + "/" + id
			for _, req := range []struct{ method, path, body string }{
				{http.MethodGet, path, ""},
				{http.MethodGet, list, ""},
				{http.MethodGet, list + "?label=t:1", ""},
				{http.MethodPost, path + "/stop", ""},
				{http.MethodPost, path + "/start", ""},
				{http.MethodPost, path + "/reinstall", `{"preserveData":true}`},
			} {
				w := httptest.NewRecorder()
				r.ServeHTTP(w, httptest.NewRequest(req.method, req.path, bytes.NewBufferString(req.body)))
				var body map[string]string
				if w.Code != http.StatusInternalServerError || json.Unmarshal(w.Body.Bytes(), &body) != nil ||
					len(body) != 1 || body["error"] == "" || strings.Contains(body["error"], "private-value") {
					t.Fatalf("%s %s returned %d: %s", req.method, req.path, w.Code, w.Body.String())
				}
			}
			if _, _, called := drv.LastReinstall(); called {
				t.Fatal("corrupt metadata reached the reinstall driver")
			}
			if status, err := drv.Status(t.Context(), id); err != nil || status != driver.StatusRunning {
				t.Fatalf("corrupt metadata changed the running workload: %s, %v", status, err)
			}
			if after, err := svc.Get(id); err != nil || after.Status != models.StatusRunning || after.WorkloadReleased {
				t.Fatalf("rejected lifecycle request changed the saved state: %v", err)
			}
		})
	}
}

type pendingSnapshotDriver struct{ driver.Driver }

func (pendingSnapshotDriver) PauseSnapshot(context.Context, string, int) error {
	return fmt.Errorf("private-provider-detail: %w", driver.ErrPausePending)
}

func (pendingSnapshotDriver) Destroy(context.Context, string) error {
	return &driver.CleanupPendingError{WorkloadReleased: true}
}

func (pendingSnapshotDriver) Logs(context.Context, string, int) (string, error) {
	return "", fmt.Errorf("private-provider-detail: %w", driver.ErrLogsUnsupported)
}

func TestSnapshotAndCleanupPendingAreNotAcknowledgedAsComplete(t *testing.T) {
	r, drv, svc, st := testRouterWithStore(t, nil)
	id := createSandbox(t, r)
	waitRunning(t, svc, id)
	pending := service.New(pendingSnapshotDriver{drv}, st, service.Config{Pool: service.Pool{ID: "local", RunnerURL: "wss://pool.example/runner", Secret: strings.Repeat("a", 40)}})
	router := NewControlRouter(NewHandler(pending), config.Default())
	path := "/api/v1/sandboxes/" + id

	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path+"/logs", nil))
	if w.Code != http.StatusNotImplemented || strings.Contains(w.Body.String(), "private-provider-detail") {
		t.Fatalf("unsupported logs: %d %s", w.Code, w.Body.String())
	}

	w = httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, path+"/stop", nil))
	var body map[string]string
	if w.Code != http.StatusServiceUnavailable || json.Unmarshal(w.Body.Bytes(), &body) != nil ||
		body["error_code"] != "pause_pending" || body["error"] != driver.ErrPausePending.Error() {
		t.Fatalf("pending snapshot: %d %s", w.Code, w.Body.String())
	}
	if sb, err := svc.Get(id); err != nil || sb.Status != models.StatusStopping || sb.WorkloadReleased {
		t.Fatalf("pending snapshot lost the running workload: %v", err)
	}
	for _, target := range []string{path, "/api/v1/sandboxes"} {
		w = httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, target, nil))
		if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), driver.ErrPausePending.Error()) ||
			strings.Contains(w.Body.String(), "private-provider-detail") {
			t.Fatalf("snapshot state on %s: %d %s", target, w.Code, w.Body.String())
		}
	}

	w = httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodDelete, path, nil))
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("pending delete: %d %s", w.Code, w.Body.String())
	}
	if sb, err := svc.Get(id); err != nil || sb.Status != models.StatusDeleting || !sb.WorkloadReleased {
		t.Fatalf("lost the pending cleanup record: %v", err)
	}
	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodDelete, path, nil))
	if w.Code != http.StatusOK {
		t.Fatalf("delete retry: %d %s", w.Code, w.Body.String())
	}
	if _, err := svc.Get(id); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("record survived confirmed cleanup: %v", err)
	}
}

func TestFileStopRejectsSupersededAndReplayedConfirmations(t *testing.T) {
	router, _, svc := testRouter(t, nil)
	ctx := t.Context()
	sb, err := svc.Create(ctx, service.CreateRequest{})
	if err != nil {
		t.Fatal(err)
	}
	waitRunning(t, svc, sb.ID)
	request := func(action, body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/sandboxes/"+sb.ID+"/"+action, bytes.NewBufferString(body)))
		return w
	}
	prepare := func(seal bool) string {
		w := request("prepare-stop", "")
		var offer struct {
			Ticket string
			Seal   bool
		}
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &offer) != nil || offer.Ticket == "" || offer.Seal != seal {
			t.Fatalf("invalid preparation: %s", w.Body.String())
		}
		return fmt.Sprintf(`{"backupKeep":1,"ticket":%q}`, offer.Ticket)
	}
	old := prepare(true)
	next := prepare(true)
	if request("confirm-stop", "{}").Code != http.StatusBadRequest || request("confirm-stop", old).Code == http.StatusOK {
		t.Fatal("invalid release accepted")
	}
	if status, err := svc.Status(ctx, sb.ID); err != nil || status != driver.StatusRunning {
		t.Fatalf("preparation stopped guest: %s %v", status, err)
	}
	if w := request("confirm-stop", next); w.Code != http.StatusOK {
		t.Fatal(w.Body.String())
	}
	if request("confirm-stop", next).Code == http.StatusOK {
		t.Fatal("confirmation replayed")
	}
	if w := request("confirm-stop", prepare(false)); w.Code != http.StatusOK {
		t.Fatal(w.Body.String())
	}
	stale := prepare(false)
	if w := request("start", ""); w.Code != http.StatusOK {
		t.Fatal(w.Body.String())
	}
	waitRunning(t, svc, sb.ID)
	if request("confirm-stop", stale).Code == http.StatusOK {
		t.Fatal("stale offer released replacement")
	}
}
