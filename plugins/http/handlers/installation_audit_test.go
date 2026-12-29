package handlers_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/cocofhu/grasp/plugins/http/handlers/internal/ports"
	"github.com/cocofhu/grasp/plugins/identity/accounts/authtest"
	auth "github.com/cocofhu/grasp/plugins/identity/accounts/httpapi"
	auditapi "github.com/cocofhu/grasp/plugins/identity/audit/api"
)

func TestInstallationAuditListExportAndPermission(t *testing.T) {
	hn := newHarness(t)

	// Configure installation → should write installation.config audit
	w := hn.seedInstallation(map[string]any{"name": "AuditInstallation", "description": "d"})
	if w.Code != http.StatusOK {
		t.Fatalf("configure installation: %d %s", w.Code, w.Body.String())
	}

	w = hn.do(http.MethodPatch, "/api/installation", map[string]any{"description": "updated"})
	if w.Code != http.StatusOK {
		t.Fatalf("update: %d %s", w.Code, w.Body.String())
	}

	// List audit (default 24h)
	w = hn.do(http.MethodGet, "/api/installation/audit?page=1&pageSize=20", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("list audit: %d %s", w.Code, w.Body.String())
	}
	var page struct {
		Items []map[string]any `json:"items"`
		Total int              `json:"total"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &page)
	if page.Total < 1 {
		t.Fatalf("expected >=2 audit events, got %d body=%s", page.Total, w.Body.String())
	}
	body := w.Body.String()
	foundActor, foundConfig := false, false
	for _, it := range page.Items {
		if it["actor"] == "admin" && it["unattributable"] == false {
			foundActor = true
		}
		if it["action"] == "installation.config" {
			payload, _ := json.Marshal(it["payload"])
			foundConfig = foundConfig || strings.Contains(string(payload), "description")
		}
	}
	if !foundConfig {
		t.Fatalf("expected installation.config audit event: %s", body)
	}
	if !foundActor {
		t.Fatalf("expected attributable admin actor in events: %s", body)
	}

	// Export JSON → meta audit
	w = hn.do(http.MethodGet, "/api/installation/audit/export?format=json&time=all", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("export json: %d %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Header().Get("Content-Disposition"), "attachment") {
		t.Fatalf("missing content-disposition: %v", w.Header())
	}

	w = hn.do(http.MethodGet, "/api/installation/audit?page=1&pageSize=20&time=all&action=audit.export", nil)
	_ = json.Unmarshal(w.Body.Bytes(), &page)
	if page.Total < 1 {
		t.Fatalf("expected export meta-audit event, got %d", page.Total)
	}

	// Export text
	w = hn.do(http.MethodGet, "/api/installation/audit/export?format=text&time=all", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("export text: %d %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "Grasp Audit Export") {
		t.Fatalf("text export header missing: %s", w.Body.String())
	}

	// Permission deny via hook (simulates read-only member)
	hn.h.CanViewAudit = func(username string) bool {
		return false
	}
	w = hn.do(http.MethodGet, "/api/installation/audit?page=1&pageSize=20", nil)
	if w.Code != http.StatusForbidden {
		t.Fatalf("want 403 for denied audit, got %d %s", w.Code, w.Body.String())
	}
	w = hn.do(http.MethodGet, "/api/installation/audit/export?format=json", nil)
	if w.Code != http.StatusForbidden {
		t.Fatalf("want 403 for denied export, got %d %s", w.Code, w.Body.String())
	}
}

type auditAuthCounter struct {
	ports.Authentication
	lookups int
}

func (a *auditAuthCounter) IsAdmin(ctx context.Context, username string) bool {
	a.lookups++
	return a.Authentication.IsAdmin(ctx, username)
}

type auditReadCounter struct {
	auditapi.Service
	reads int
}

func (a *auditReadCounter) ListPage(f auditapi.Filter) ([]auditapi.Event, int64, error) {
	a.reads++
	return a.Service.ListPage(f)
}

func (a *auditReadCounter) CountStats(f auditapi.Filter) (auditapi.Stats, error) {
	a.reads++
	return a.Service.CountStats(f)
}

func (a *auditReadCounter) ListAllMatching(f auditapi.Filter, limit int) ([]auditapi.Event, error) {
	a.reads++
	return a.Service.ListAllMatching(f, limit)
}

func (a *auditReadCounter) ListFacets(f auditapi.Filter) (auditapi.Facets, error) {
	a.reads++
	return a.Service.ListFacets(f)
}

func TestAuditReadsUseSessionWithoutRoleLookup(t *testing.T) {
	h := newHarness(t)
	authtest.SeedAccount(t, h.db, "auditor", "fixture-password", true)
	login := h.do(http.MethodPost, "/api/auth/login", map[string]string{"username": "auditor", "password": "fixture-password"})
	var adminCookie string
	for _, cookie := range login.Result().Cookies() {
		if cookie.Name == auth.CookieName {
			adminCookie = cookie.Value
		}
	}
	if adminCookie == "" {
		t.Fatalf("admin login returned %d", login.Code)
	}
	roles := &auditAuthCounter{Authentication: h.h.Auth}
	events := &auditReadCounter{Service: h.h.Audit}
	h.h.Auth, h.h.Audit = roles, events
	for _, suffix := range []string{"", "/facets", "/export"} {
		path := "/api/installation/audit" + suffix + "?time=all"
		for _, cookie := range []string{h.cookie, adminCookie} {
			before := events.reads
			w := h.doWithCookie(http.MethodGet, path, nil, cookie)
			if w.Code != http.StatusOK || events.reads == before || roles.lookups != 0 {
				t.Fatalf("%s: status=%d reads=%d role lookups=%d", path, w.Code, events.reads-before, roles.lookups)
			}
		}
		before := events.reads
		if w := h.doWithCookie(http.MethodGet, path, nil, ""); w.Code != http.StatusUnauthorized {
			t.Fatalf("anonymous %s: status=%d", path, w.Code)
		}
		h.h.CanViewAudit = func(user string) bool { return user != "auditor" }
		w := h.doWithCookie(http.MethodGet, path, nil, adminCookie)
		h.h.CanViewAudit = nil
		if w.Code != http.StatusForbidden || events.reads != before || roles.lookups != 0 {
			t.Fatalf("denied %s: status=%d reads=%d role lookups=%d", path, w.Code, events.reads-before, roles.lookups)
		}
	}

	c, _ := gin.CreateTestContext(nil)
	access := h.h.AuditRouteConfig().CanView
	if access(c) {
		t.Fatal("missing session accepted with authentication enabled")
	}
	h.h.Auth = nil
	if !access(c) {
		t.Fatal("audit disabled without an authentication backend")
	}
}
