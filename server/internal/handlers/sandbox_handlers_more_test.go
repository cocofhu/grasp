package handlers_test

import (
	"net/http"
	"testing"
)

func TestListGetSandboxHandlers(t *testing.T) {
	hn := newHarness(t)
	w := hn.do("GET", "/api/sandboxes", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("list: %d", w.Code)
	}
	w = hn.do("GET", "/api/sandboxes/abc", nil)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("bad id: %d", w.Code)
	}
	w = hn.do("GET", "/api/sandboxes/99", nil)
	if w.Code != http.StatusNotFound {
		t.Fatalf("missing: %d", w.Code)
	}
	w = hn.do("POST", "/api/sandboxes/99/stop", nil)
	if w.Code != http.StatusNotFound {
		t.Fatalf("missing sandbox stop=%d", w.Code)
	}
}
