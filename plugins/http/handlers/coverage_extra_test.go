package handlers_test

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	auth "github.com/cocofhu/grasp/plugins/identity/accounts/httpapi"
	mcp "github.com/cocofhu/grasp/plugins/mcp/host"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
)

func TestGetSessionPreview(t *testing.T) {
	hn := newHarness(t)
	preview := newPreviewFixture(hn.db, hn.h.Sbx.Manager())
	hn.host.SetPreviewStore(preview)
	hn.h.Preview = preview

	_ = preview.ReplacePreview(t.Context(), mcp.PreviewPort{
		SessionID: "chat1", Port: 3000, Label: "app",
		ProxyURL: "/preview/chat1/3000/", Healthy: true, RegisteredAt: time.Now(),
	})

	seedM4HTTPRows(t, hn, &conversationschema.Conversation{ID: "chat1", UserID: "admin"}, &conversationschema.Conversation{ID: "missing", UserID: "admin"}, &conversationschema.Conversation{ID: "foreign", UserID: "other"})
	if res := hn.do("GET", "/api/conversations/foreign/preview", nil); res.Code != http.StatusNotFound {
		t.Fatalf("foreign preview: %d", res.Code)
	}
	var body struct {
		Preview *mcp.PreviewPort `json:"preview"`
	}
	w := hn.do("GET", "/api/conversations/chat1/preview", nil)
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || w.Code != http.StatusOK ||
		body.Preview == nil || body.Preview.Port != 3000 || body.Preview.Label != "app" {
		t.Fatalf("active preview: %d %s (%v)", w.Code, w.Body.String(), err)
	}

	w = hn.do("GET", "/api/conversations/missing/preview", nil)
	if w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != `{"preview":null}` {
		t.Fatalf("missing preview: %d %s", w.Code, w.Body.String())
	}

	hn.h.MCP = nil
	w = hn.do("GET", "/api/conversations/chat1/preview", nil)
	if w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != `{"preview":null}` {
		t.Fatalf("nil mcp: %d %s", w.Code, w.Body.String())
	}
}

func TestPreviewProxyUnavailable(t *testing.T) {
	hn := newHarness(t)
	// Preview nil → 503
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/preview/r/3000/", nil)
	req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: hn.cookie})
	hn.r.ServeHTTP(w, req)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("nil preview: %d %s", w.Code, w.Body.String())
	}

	preview := newPreviewFixture(hn.db, hn.h.Sbx.Manager())
	hn.h.Preview = preview
	hn.host.SetPreviewStore(preview)

	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/preview/r/bad/", nil)
	req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: hn.cookie})
	hn.r.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("bad port: %d", w.Code)
	}
}

func TestSandboxInject(t *testing.T) {
	hn := newHarness(t)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/sandbox-inject/abc", nil)
	hn.r.ServeHTTP(w, req)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("nil store: %d", w.Code)
	}

	store := gateway.NewBundleStore()
	id, token := store.Put([]byte("tarball"), time.Minute)

	hn.h.InjectBundles = store

	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/sandbox-inject/"+id, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	hn.r.ServeHTTP(w, req)
	if w.Code != http.StatusOK || w.Body.String() != "tarball" {
		t.Fatalf("inject get: %d %s", w.Code, w.Body.String())
	}
}

func TestExportImportAgentHandlers(t *testing.T) {
	hn := newHarness(t)
	seedAgent(t, hn, "ZipAgent")

	w := hn.do("GET", "/api/agents/ZipAgent/export", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("export: %d %s", w.Code, w.Body.String())
	}
	if ct := w.Header().Get("Content-Type"); ct != "application/zip" {
		t.Fatalf("content-type=%q", ct)
	}
	zipBytes := append([]byte(nil), w.Body.Bytes()...)

	w = hn.do("GET", "/api/agents/missing/export", nil)
	if w.Code != http.StatusNotFound {
		t.Fatalf("missing export: %d", w.Code)
	}

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("targetName", "ImportedAgent")
	_ = mw.WriteField("mode", "create")
	fw, err := mw.CreateFormFile("file", "agent.zip")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write(zipBytes); err != nil {
		t.Fatal(err)
	}
	_ = mw.Close()

	w = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/agents/import", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: hn.cookie})
	hn.r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("import: %d %s", w.Code, w.Body.String())
	}

	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/agents/import", nil)
	req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: hn.cookie})
	hn.r.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("import no file: %d", w.Code)
	}
}
