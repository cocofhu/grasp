package handlers_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	auditapi "github.com/cocofhu/grasp/plugins/identity/audit/api"
	auditschema "github.com/cocofhu/grasp/plugins/identity/audit/schema"
)

func TestM4AuditHTTPContract(t *testing.T) {
	hn := newHarness(t)
	contract := newM4HTTPContract(t, hn)
	const audit = "/api/installation/audit"
	const export = audit + "/export"
	const facets = audit + "/facets"

	contract.request("empty_list", http.MethodGet, audit+"?time=all", nil, 200)
	contract.request("empty_facets", http.MethodGet, facets+"?time=all", nil, 200)
	contract.record("unauthenticated", hn.doWithCookie(http.MethodGet, audit, nil, ""), 401)
	contract.request("invalid_page", http.MethodGet, audit+"?page=0", nil, 400)
	contract.request("invalid_page_size", http.MethodGet, audit+"?pageSize=101", nil, 400)
	contract.request("invalid_from", http.MethodGet, audit+"?from=bad", nil, 400)
	contract.request("invalid_to", http.MethodGet, facets+"?to=bad", nil, 400)
	contract.request("invalid_export_format", http.MethodGet, export+"?format=csv", nil, 400)

	first := time.Date(2025, 2, 3, 4, 5, 6, 0, time.UTC)
	latest := first.Add(time.Hour)
	seedM4HTTPRows(t, hn,
		&auditschema.AuditEvent{ID: "aud-a", OccurredAt: first, Actor: "member", CallerKind: auditapi.CallerKindMember,
			Action: "session.start", ResourceType: "session", ResourceID: "chat-a", SessionID: "chat-a", Outcome: auditapi.AuditOutcomeOK, Summary: "started"},
		&auditschema.AuditEvent{ID: "aud-b", OccurredAt: latest, Actor: "remote", CallerKind: auditapi.CallerKindExternal,
			Action: auditapi.AuditActionMCPCall, ResourceType: "mcp", ResourceID: "read_file", SessionID: "chat-a", Outcome: auditapi.AuditOutcomeFail,
			Summary: "read audit fixture", Payload: map[string]any{"token": "****", "details": map[string]any{"n": 2}}},
		&auditschema.AuditEvent{ID: "aud-c", OccurredAt: latest, Actor: "system", Unattributable: true, CallerKind: auditapi.CallerKindSystem,
			Action: "session.cancelled", ResourceType: "session", ResourceID: "chat-a", SessionID: "chat-a", Outcome: auditapi.AuditOutcomeOK},
		&auditschema.AuditEvent{ID: "aud-d", OccurredAt: first, Actor: "member", CallerKind: auditapi.CallerKindMember,
			Action: auditapi.AuditActionInstallationConfig, ResourceID: "unclassified", Outcome: auditapi.AuditOutcomeOK, Payload: map[string]any{}},
	)
	contract.request("first_page", http.MethodGet, audit+"?time=all&pageSize=2", nil, 200)
	contract.request("second_page", http.MethodGet, audit+"?time=all&page=2&pageSize=2", nil, 200)
	contract.request("filtered_list", http.MethodGet, audit+"?time=all&sessionId=chat-a&action=mcp&resource=mcp%2Fread_file&callerKind=external&search=fixture", nil, 200)
	contract.request("explicit_time_bounds", http.MethodGet, audit+"?time=24h&from=2025-02-03T04:05:06Z&to=2025-02-03T04:05:06Z", nil, 200)
	normalizeAuditFacetTime(t, contract.request("scoped_facets", http.MethodGet, facets+"?time=all&sessionId=chat-a", nil, 200), latest)
	normalizeAuditFacetTime(t, contract.request("global_facets", http.MethodGet, facets+"?time=all", nil, 200), latest)

	jsonExport := hn.do(http.MethodGet, export+"?time=all&format=JSON&sessionId=chat-a&pageSize=1", nil)
	if got := jsonExport.Header().Get("Content-Disposition"); got != `attachment; filename="installation-audit.json"` {
		t.Fatalf("JSON export attachment = %q", got)
	}
	contract.record("json_export", jsonExport, 200)

	before := time.Now()
	textExport := hn.do(http.MethodGet, export+"?time=all&format=txt&sessionId=chat-a", nil)
	after := time.Now()
	if got := textExport.Header().Get("Content-Disposition"); got != `attachment; filename="installation-audit.txt"` {
		t.Fatalf("text export attachment = %q", got)
	}
	if textExport.Code != 200 {
		t.Fatalf("text export status %d, body %s", textExport.Code, textExport.Body)
	}
	lines := strings.SplitN(textExport.Body.String(), "\n", 3)
	if len(lines) != 3 || !strings.HasPrefix(lines[1], "Exported: ") {
		t.Fatalf("missing export time in %q", textExport.Body)
	}
	exportedAt, err := time.Parse(time.RFC3339, strings.TrimPrefix(lines[1], "Exported: "))
	if err != nil || exportedAt.Before(before.Truncate(time.Second)) || exportedAt.After(after.Truncate(time.Second)) {
		t.Fatalf("export time = %q, request [%s, %s]", lines[1], before, after)
	}
	lines[1] = "Exported: <request-time>"
	contract.responses["text_export"] = m4HTTPResponse{
		Status: textExport.Code, ContentType: textExport.Header().Get("Content-Type"),
		CacheControl: textExport.Header().Get("Cache-Control"), Body: strings.Join(lines, "\n"),
	}

	hn.h.CanViewAudit = func(string) bool { return false }
	contract.request("denied_list", http.MethodGet, audit, nil, 403)
	contract.request("denied_facets", http.MethodGet, facets, nil, 403)
	contract.request("denied_export", http.MethodGet, export, nil, 403)
	hn.h.CanViewAudit = nil

	var exported []auditschema.AuditEvent
	if err := hn.db.Where("action = ?", auditapi.AuditActionAuditExport).Order("occurred_at asc, id asc").Find(&exported).Error; err != nil {
		t.Fatal(err)
	}
	if len(exported) != 2 {
		t.Fatalf("export audit events = %d, want 2", len(exported))
	}
	for i, format := range []string{"json", "text"} {
		entry := exported[i]
		if entry.Actor != "admin" || entry.Outcome != auditapi.AuditOutcomeOK || entry.ResourceType != "audit" || entry.ResourceID != "export" || entry.Payload["format"] != format || entry.Payload["count"] != float64(3) {
			t.Fatalf("%s export audit event = %#v", format, entry)
		}
	}

	hn.h.Audit = nil
	contract.request("unavailable_list", http.MethodGet, audit, nil, 503)
	contract.request("unavailable_facets", http.MethodGet, facets, nil, 503)
	contract.request("unavailable_export", http.MethodGet, export, nil, 503)
	contract.assertGolden("audit_m4_contract.json")
}

func normalizeAuditFacetTime(t *testing.T, body any, latest time.Time) {
	t.Helper()
	sessions := body.(map[string]any)["sessions"].([]any)
	if len(sessions) != 1 {
		t.Fatalf("audit sessions = %#v, want one session", sessions)
	}
	session := sessions[0].(map[string]any)
	const layout = "2006-01-02 15:04"
	if got, want := session["label"], latest.Local().Format(layout)+" · chat-a"; got != want {
		t.Fatalf("audit session label = %q, want %q", got, want)
	}
	session["label"] = latest.UTC().Format(layout) + " · chat-a"
}
