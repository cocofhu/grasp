package mcp

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestAcceptsEventStream(t *testing.T) {
	for _, tc := range []struct {
		value string
		want  bool
	}{
		{"", false}, {"application/json", false}, {"*/*", false},
		{"text/event-stream", true}, {"application/json, text/event-stream; q=0.5", true},
		{"text/event-stream; q=0", false}, {"text/event-stream; q=bogus", false},
		{"text/event-stream; q=2", false}, {"text/event-stream; broken", false},
	} {
		if got := acceptsEventStream(tc.value); got != tc.want {
			t.Errorf("Accept %q: got %v want %v", tc.value, got, tc.want)
		}
	}
}

type brokenMCPBody struct{}

func (brokenMCPBody) Read([]byte) (int, error) { return 0, errors.New("broken request body") }
func (brokenMCPBody) Close() error             { return nil }

func TestRunHTTPTransportErrorsAndLegacyPOST(t *testing.T) {
	h := newToolHost(&memoryArtifacts{})
	token := grantScope(h, "r")
	sid := h.newToolSession("r")
	for _, tc := range []struct {
		name, method, session, accept, body string
		status                              int
	}{
		{"legacy ping", "POST", "", "", `{"jsonrpc":"2.0","id":1,"method":"ping"}`, 200},
		{"notification", "POST", sid, "", `{"jsonrpc":"2.0","method":"notifications/initialized"}`, 202},
		{"parse error", "POST", "", "", `{`, 400},
		{"missing GET session", "GET", "", "text/event-stream", "", 400},
		{"missing DELETE session", "DELETE", "", "", "", 400},
		{"unknown session is re-adopted", "POST", "missing", "", `{"jsonrpc":"2.0","id":1,"method":"ping"}`, 200},
		{"unknown session DELETE is a no-op", "DELETE", "gone", "", "", 200},
		{"invalid session id", "POST", "bad id", "", `{"jsonrpc":"2.0","id":1,"method":"ping"}`, 404},
		{"wrong Accept", "GET", sid, "application/json", "", 406},
		{"unsupported method", "PUT", "", "", "", 405},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(tc.method, "/mcp", strings.NewReader(tc.body))
			r.Header.Set(mcpSessionHeader, tc.session)
			r.Header.Set("Accept", tc.accept)
			w := httptest.NewRecorder()
			h.ServeSessionHTTP(w, r, "r", token)
			if w.Code != tc.status {
				t.Fatalf("status=%d want=%d body=%s", w.Code, tc.status, w.Body)
			}
			if tc.status == 202 && w.Body.Len() != 0 {
				t.Fatal("notification must not return a body")
			}
		})
	}
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/mcp", nil)
	r.Body = brokenMCPBody{}
	h.ServeSessionHTTP(w, r, "r", token)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("broken body: %d", w.Code)
	}
	w = httptest.NewRecorder()
	h.ServeSessionHTTP(w, r, "r", "wrong")
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("wrong token: %d", w.Code)
	}
	h.deleteToolSession("r", sid)
	w = httptest.NewRecorder()
	h.serveToolStream(w, httptest.NewRequest(http.MethodGet, "/mcp", nil), "r", sid, nil)
	if w.Code != http.StatusNotFound {
		t.Fatal("session removed during GET must fail closed")
	}
	for _, origin := range []string{"https://mcp.example", "https://evil.example", "null", "http://mcp.example/path", "http://%"} {
		r := httptest.NewRequest(http.MethodPost, "https://mcp.example/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`))
		r.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		h.ServeSessionHTTP(w, r, "r", token)
		want := http.StatusForbidden
		if origin == "https://mcp.example" {
			want = http.StatusOK
		}
		if w.Code != want {
			t.Errorf("Origin %q: status=%d want=%d", origin, w.Code, want)
		}
	}
}

// A session ID the server forgot (restart, another replica) is re-adopted for
// a valid token, but never once the scope ended or while another conversation holds it.
func TestRunHTTPReadoptsUnknownSessionOnlyForBoundToken(t *testing.T) {
	h := newToolHost(&memoryArtifacts{})
	token := grantScope(h, "r")
	sid := h.newToolSession("r")
	h.closeToolSessionsLocked("r")
	ping := func(tok string) int {
		r := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`))
		r.Header.Set(mcpSessionHeader, sid)
		w := httptest.NewRecorder()
		h.ServeSessionHTTP(w, r, "r", tok)
		return w.Code
	}
	if got := ping(token); got != http.StatusOK {
		t.Fatalf("valid token with forgotten session: %d", got)
	}
	if !h.hasToolSession("r", sid) {
		t.Fatal("forgotten session must be re-registered")
	}
	grantScope(h, "other")
	foreign := h.newToolSession("other")
	if h.adoptToolSession("r", foreign) {
		t.Fatal("a session live under another conversation must not be adopted")
	}
	endScope(h, "r")
	if got := ping(token); got != http.StatusUnauthorized {
		t.Fatalf("ended scope must stay closed: %d", got)
	}
}

// A transport that cannot flush must release its subscription immediately.
type unflushableMCPWriter struct{ header http.Header }

func (w *unflushableMCPWriter) Header() http.Header       { return w.header }
func (*unflushableMCPWriter) Write(p []byte) (int, error) { return len(p), nil }
func (*unflushableMCPWriter) WriteHeader(int)             {}

func TestToolStreamCannotFlushReleasesSubscription(t *testing.T) {
	h := newToolHost(&memoryArtifacts{})
	grantScope(h, "r")
	sid := h.newToolSession("r")
	w := &unflushableMCPWriter{header: make(http.Header)}
	h.serveToolStream(w, httptest.NewRequest(http.MethodGet, "/mcp", nil), "r", sid, nil)
	if h.toolSessions["r"][sid].stream != nil {
		t.Fatal("unflushable stream leaked a subscription")
	}
	h.deleteToolSession("r", sid)
}

func TestToolStreamCanceledRequestReleasesSubscription(t *testing.T) {
	h := newToolHost(&memoryArtifacts{})
	grantScope(h, "r")
	sid := h.newToolSession("r")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := httptest.NewRequest(http.MethodGet, "/mcp", nil).WithContext(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		h.serveToolStream(httptest.NewRecorder(), r, "r", sid, nil)
	}()
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("canceled request did not release its stream")
	}
	if h.toolSessions["r"][sid].stream != nil {
		t.Fatal("canceled request leaked a subscription")
	}
}

func TestCloseToolStreamsEndsStreamsKeepsSessions(t *testing.T) {
	h := newToolHost(&memoryArtifacts{})
	grantScope(h, "r")
	sid := h.newToolSession("r")
	done := make(chan struct{})
	go func() {
		defer close(done)
		h.serveToolStream(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/mcp", nil), "r", sid, nil)
	}()
	for i := 0; i < 100; i++ {
		h.mu.Lock()
		open := h.toolSessions["r"][sid].stream != nil
		h.mu.Unlock()
		if open {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	h.CloseToolStreams()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("CloseToolStreams did not end the stream")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if s := h.toolSessions["r"][sid]; s == nil || s.stream != nil {
		t.Fatalf("session = %+v, want kept without a stream", s)
	}
}
