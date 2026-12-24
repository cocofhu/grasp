package handlers_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

func TestProjectSandboxHasNoDeletionRoute(t *testing.T) {
	h := newHarness(t)
	seedM4HTTPRows(t, h, &sandboxschema.Sandbox{ID: 301, Name: "saved", ProjectID: "saved", ProjectOwner: "admin", Status: sandboxstate.SandboxStatusStopped})
	for _, path := range []string{"/api/sandboxes/301", "/api/sandboxes/999"} {
		if w := h.do(http.MethodDelete, path, nil); w.Code != http.StatusNotFound {
			t.Fatalf("DELETE %s: %d", path, w.Code)
		}
	}
	if w := h.do(http.MethodGet, "/api/sandboxes/301", nil); w.Code != http.StatusOK {
		t.Fatalf("saved sandbox missing %d", w.Code)
	}
}

func TestProjectSandboxConcealsOtherUsersGuests(t *testing.T) {
	h := newHarness(t)
	row := sandboxschema.Sandbox{ID: 302, Name: "private-guest", ProjectID: "private", ProjectOwner: "bob", Status: sandboxstate.SandboxStatusRunning, Token: "unshared"}
	seedM4HTTPRows(t, h, &row)
	for _, suffix := range []string{"", "/desktop", "/terminal", "/log", "/stop"} {
		method := http.MethodGet
		if suffix == "/stop" {
			method = http.MethodPost
		}
		if w := h.do(method, "/api/sandboxes/302"+suffix, nil); w.Code != http.StatusNotFound || strings.Contains(w.Body.String(), row.Token) {
			t.Fatalf("foreign request %s: %d", suffix, w.Code)
		}
	}
	if w := h.do(http.MethodGet, "/api/sandboxes", nil); w.Code != http.StatusOK || strings.Contains(w.Body.String(), row.Name) {
		t.Fatal("foreign guest listed")
	}
	w := h.do(http.MethodPost, "/api/sandboxes/cleanup", nil)
	if w.Code != http.StatusOK || w.Body.String() != `{"stopped":0,"skipped":0,"failed":0}` {
		t.Fatalf("foreign guest selected by bulk reclaim: %s", w.Body)
	}
}
