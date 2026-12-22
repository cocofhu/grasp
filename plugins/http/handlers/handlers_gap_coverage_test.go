package handlers_test

import (
	"bytes"
	"errors"
	"github.com/cocofhu/grasp/internal/plugintest"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/cocofhu/grasp/plugins/mcp/host/mcptest"
	artifactschema "github.com/cocofhu/grasp/plugins/artifact/schema"
	auth "github.com/cocofhu/grasp/plugins/identity/accounts/httpapi"
)

type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, errors.New("read fail") }

func TestMCPRPCNotificationAndReadError(t *testing.T) {
	h := newHarness(t)
	tok := mcptest.Grant(h.host, "chat-mcp-gap")

	req := httptest.NewRequest(http.MethodPost, "/mcp/sessions/chat-mcp-gap",
		bytes.NewReader([]byte(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)))
	req.Header.Set("Authorization", "Bearer "+tok)
	w := httptest.NewRecorder()
	h.r.ServeHTTP(w, req)
	if w.Code != http.StatusAccepted {
		t.Fatalf("notification ack: %d", w.Code)
	}
	if w.Body.Len() != 0 {
		t.Fatalf("notification should have empty body, got %q", w.Body.String())
	}

	req = httptest.NewRequest(http.MethodPost, "/mcp/sessions/chat-mcp-gap",
		bytes.NewReader([]byte(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`)))
	req.Header.Set("Authorization", "Bearer "+tok)
	w = httptest.NewRecorder()
	h.r.ServeHTTP(w, req)
	sid := w.Header().Get("Mcp-Session-Id")
	if w.Code != http.StatusOK || sid == "" {
		t.Fatalf("initialize session: %d %s", w.Code, w.Body)
	}

	req = httptest.NewRequest(http.MethodDelete, "/mcp/sessions/chat-mcp-gap", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Mcp-Session-Id", sid)
	w = httptest.NewRecorder()
	h.r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("delete ack: %d", w.Code)
	}

	req = httptest.NewRequest(http.MethodPost, "/mcp/sessions/chat-mcp-gap", errReader{})
	req.Header.Set("Authorization", "Bearer "+tok)
	w = httptest.NewRecorder()
	h.r.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("read body error: %d %s", w.Code, w.Body.String())
	}
}

func TestImportAgentValidationBranches(t *testing.T) {
	h := newHarness(t)
	req := httptest.NewRequest(http.MethodPost, "/api/agents/import", nil)
	req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: h.cookie})
	w := httptest.NewRecorder()
	h.r.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("missing file: %d", w.Code)
	}

	var buf bytes.Buffer
	req = httptest.NewRequest(http.MethodPost, "/api/agents/import", &buf)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: h.cookie})
	w = httptest.NewRecorder()
	h.r.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("missing targetName: %d %s", w.Code, w.Body.String())
	}
}

func TestListArtifactsPaged(t *testing.T) {
	plugintest.Requires(t, "artifact")
	h := newHarness(t)
	now := time.Now()
	seedArtifactOwner(t, h.db, "chat-artifacts-paged")
	h.db.Create(&artifactschema.Artifact{ID: "art-page", SessionID: "chat-artifacts-paged", Name: "a.md", Kind: "markdown", CreatedAt: now})

	if w := h.do(http.MethodGet, "/api/artifacts?page=1&pageSize=5", nil); w.Code != http.StatusOK {
		t.Fatalf("paged artifacts: %d %s", w.Code, w.Body.String())
	}
}

func TestImportAgentBadZip(t *testing.T) {
	h := newHarness(t)
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("targetName", "BadZipAgent")
	_ = mw.WriteField("mode", "create")
	fw, _ := mw.CreateFormFile("file", "agent.zip")
	_, _ = fw.Write([]byte("not-a-zip"))
	_ = mw.Close()

	req := httptest.NewRequest(http.MethodPost, "/api/agents/import", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: h.cookie})
	w := httptest.NewRecorder()
	h.r.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("bad zip import: %d %s", w.Code, w.Body.String())
	}
}

func TestImportAgentDefaultMode(t *testing.T) {
	h := newHarness(t)
	seedAgent(t, h, "ZipMode")
	w := h.do(http.MethodGet, "/api/agents/ZipMode/export", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("export: %d", w.Code)
	}
	zipBytes := append([]byte(nil), w.Body.Bytes()...)

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("targetName", "ImportedDefaultMode")
	fw, _ := mw.CreateFormFile("file", "agent.zip")
	_, _ = fw.Write(zipBytes)
	_ = mw.Close()

	req := httptest.NewRequest(http.MethodPost, "/api/agents/import", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: h.cookie})
	rec := httptest.NewRecorder()
	h.r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("import default mode: %d %s", rec.Code, rec.Body.String())
	}
}
