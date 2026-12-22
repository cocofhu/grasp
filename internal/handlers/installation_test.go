package handlers_test

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestInstallationMaintenanceReportsPendingDrain(t *testing.T) {
	h := newHarness(t)
	called := false
	h.h.Maintenance = func(_ context.Context, begin bool) (map[string]any, error) {
		called = true
		if begin {
			return map[string]any{"safeToStop": false, "chatThreads": 1}, errors.New("draining")
		}
		return map[string]any{"safeToStop": false}, nil
	}
	w := h.do("POST", "/api/installation/maintenance", nil)
	if called || w.Code != 403 {
		t.Fatalf("maintenance requires administrator: %d %s", w.Code, w.Body)
	}
	enableAdmin(t, h.db)
	w = h.do("POST", "/api/installation/maintenance", nil)
	if !called || w.Code != 409 || !strings.Contains(w.Body.String(), `"chatThreads":1`) || !strings.Contains(w.Body.String(), `"safeToStop":false`) {
		t.Fatalf("drain=%d %s", w.Code, w.Body)
	}
	w = h.do("GET", "/api/installation/maintenance", nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"safeToStop":false`) {
		t.Fatalf("status=%d %s", w.Code, w.Body)
	}
}
