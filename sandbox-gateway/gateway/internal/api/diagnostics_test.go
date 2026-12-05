package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"sandbox-gateway/internal/store"
)

func TestDiagnosticEventsRequireAuthAndSurviveDeletion(t *testing.T) {
	r, _, svc := testRouter(t, []string{"test-diagnostic-key"})
	request := func(method, path, body string, authorized bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Request-ID", "diag-correlation-test")
		if authorized {
			req.Header.Set("Authorization", "Bearer test-diagnostic-key")
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}
	created := request(http.MethodPost, "/api/v1/sandboxes", `{"env":{"SECRET_STUB":"never-export-this"}}`, true)
	var sandbox struct{ ID string }
	if created.Code >= 300 || json.Unmarshal(created.Body.Bytes(), &sandbox) != nil || sandbox.ID == "" {
		t.Fatalf("create %d %s", created.Code, created.Body.String())
	}
	waitRunning(t, svc, sandbox.ID)
	if _, err := svc.DiagnosticEvents(t.Context(), sandbox.ID, 0, 20); err != nil {
		t.Fatal(err)
	}
	path := "/api/v1/sandboxes/" + sandbox.ID
	if response := request(http.MethodDelete, path, "", true); response.Code >= 300 {
		t.Fatalf("destroy %d %s", response.Code, response.Body.String())
	}
	if response := request(http.MethodGet, path+"/events", "", false); response.Code != 401 {
		t.Fatalf("authorization = %d", response.Code)
	}
	if response := request(http.MethodGet, path+"/events?after=9223372036854775808", "", true); response.Code != 400 {
		t.Fatalf("invalid cursor = %d", response.Code)
	}
	response := request(http.MethodGet, path+"/events", "", true)
	var page store.DiagnosticPage
	if response.Code != 200 || json.Unmarshal(response.Body.Bytes(), &page) != nil || strings.Contains(response.Body.String(), "never-export-this") {
		t.Fatalf("events %d %s", response.Code, response.Body.String())
	}
	if len(page.Events) < 4 || page.Events[0].Kind != "create.accepted" || page.Events[len(page.Events)-1].Kind != "destroy.done" {
		t.Fatalf("events = %+v", page.Events)
	}
	if page.Events[1].RequestID != "diag-correlation-test" || page.Events[1].Instance == "" {
		t.Fatalf("missing provision correlation = %+v", page.Events[1])
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	requestWithCancelledQuery := httptest.NewRequestWithContext(ctx, http.MethodGet, path+"/events", nil)
	requestWithCancelledQuery.Header.Set("Authorization", "Bearer test-diagnostic-key")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, requestWithCancelledQuery)
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("cancelled storage request = %d", w.Code)
	}
}
