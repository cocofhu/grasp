package handlers_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/kernel/lifecycle"
	"github.com/cocofhu/grasp/plugins/identity/installation"
	installationapi "github.com/cocofhu/grasp/plugins/identity/installation/api"
	config "github.com/cocofhu/grasp/plugins/identity/settings"
)

func TestSettingsAndLiveEndpoints(t *testing.T) {
	h := newHarness(t)
	h.h.Settings = installation.NewSettingsService(h.db, config.Config{MaxSandboxes: 2})
	h.h.Shutdown = lifecycle.NewCoordinator(600 * time.Second)

	if w := h.do("GET", "/api/live", nil); w.Code != 200 {
		t.Fatalf("live: %d", w.Code)
	}
	if w := h.do("GET", "/api/settings", nil); w.Code != 200 {
		t.Fatalf("get settings: %d %s", w.Code, w.Body)
	}
	if w := h.do("PUT", "/api/settings", map[string]any{
		"unknown_setting": "x",
		"max_sandboxes":   4,
	}); w.Code != http.StatusBadRequest {
		t.Fatalf("read-only/unknown setting accepted: %d %s", w.Code, w.Body)
	}
	if w := h.do("PUT", "/api/settings", map[string]any{
		installationapi.KeyBrandProductName: "Acme",
	}); w.Code != http.StatusForbidden {
		t.Fatalf("non-admin brand update: %d %s", w.Code, w.Body)
	}
	enableAdmin(t, h.db)
	if w := h.do("PUT", "/api/settings", map[string]any{
		installationapi.KeyBrandProductName:  " Acme ",
		installationapi.KeyBrandHomeSubtitle: " Build clearly ",
	}); w.Code != http.StatusOK {
		t.Fatalf("admin brand update: %d %s", w.Code, w.Body)
	}
	if got, err := h.h.Settings.Read(); err != nil || got.Brand.ProductName != "Acme" || got.Brand.HomeSubtitle != "Build clearly" {
		t.Fatalf("saved brand: %+v, %v", got, err)
	}
	if w := h.do("PUT", "/api/settings", map[string]any{
		installationapi.KeyBrandProductName: string(make([]rune, installationapi.BrandProductNameMaxLength+1)),
	}); w.Code != http.StatusBadRequest {
		t.Fatalf("overlong brand update: %d %s", w.Code, w.Body)
	}
	if w := h.do("PUT", "/api/settings", map[string]int{
		installationapi.KeyMaxSandboxes: 3,
		installationapi.KeyAgentIdleMin: 25,
	}); w.Code != http.StatusBadRequest {
		t.Fatalf("update settings: %d %s", w.Code, w.Body)
	}
	if w := h.do("PUT", "/api/settings", "bad"); w.Code != 400 {
		t.Fatalf("update settings bad body: %d", w.Code)
	}
	if w := h.do("PUT", "/api/settings", map[string]int{
		installationapi.KeyMaxSandboxes: 0,
	}); w.Code != 400 {
		t.Fatalf("read-only setting accepted: %d", w.Code)
	}

	h.shutdownCoordinator().BeginDraining()
	if w := h.do("GET", "/api/health", nil); w.Code != 503 {
		t.Fatalf("health draining: %d %s", w.Code, w.Body)
	}
}

func TestHealthReportsDBError(t *testing.T) {
	h := newHarness(t)
	if w := h.do("GET", "/api/health", nil); w.Code != 200 {
		t.Fatalf("health ok: %d %s", w.Code, w.Body)
	}
	sqlDB, err := h.db.DB()
	if err != nil {
		t.Fatal(err)
	}
	if err := sqlDB.Close(); err != nil {
		t.Fatal(err)
	}
	if w := h.do("GET", "/api/health", nil); w.Code != 503 || !strings.Contains(w.Body.String(), "db_error") {
		t.Fatalf("health db down: %d %s", w.Code, w.Body)
	}
}
