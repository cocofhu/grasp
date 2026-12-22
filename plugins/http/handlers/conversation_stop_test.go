package handlers_test

import (
	"net/http"
	"testing"
)

func TestRemovedSessionLifecycleRoutes(t *testing.T) {
	h := newHarness(t)
	for route, method := range map[string]string{"stop": http.MethodPost, "resume": http.MethodPost, "wake": http.MethodPost, "keep-alive": http.MethodPut, "backups": http.MethodGet} {
		if res := h.do(method, "/api/conversations/example/"+route, nil); res.Code != http.StatusNotFound {
			t.Fatalf("obsolete session route %s: %d", route, res.Code)
		}
	}
}
