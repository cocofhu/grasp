package handlers_test

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/cocofhu/grasp/plugins/mcp/host/mcptest"
)

func TestRunMCPTransportHTTPContract(t *testing.T) {
	const sessionID = "mcp-contract"
	const path = "/mcp/sessions/" + sessionID
	const sessionHeader = "Mcp-Session-Id"

	hn := newHarness(t)
	contract := newM4HTTPContract(t, hn)
	token := mcptest.Grant(hn.host, sessionID)
	authorization := "Bearer " + token
	call := func(ctx context.Context, method, auth, session, accept, origin, body string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequestWithContext(ctx, method, path, strings.NewReader(body))
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		if session != "" {
			req.Header.Set(sessionHeader, session)
		}
		if accept != "" {
			req.Header.Set("Accept", accept)
		}
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		w := httptest.NewRecorder()
		hn.r.ServeHTTP(w, req)
		return w
	}
	ctx := t.Context()
	check := func(name string, w *httptest.ResponseRecorder, status int, contentType, body string) {
		t.Helper()
		if w.Code != status || w.Header().Get("Content-Type") != contentType || w.Body.String() != body {
			t.Fatalf("%s = %d %q %q, want %d %q %q", name, w.Code, w.Header().Get("Content-Type"), w.Body.String(), status, contentType, body)
		}
	}
	const plainText = "text/plain; charset=utf-8"
	for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodDelete} {
		check("unauthorized "+method, call(ctx, method, "", "", "", "", ""), http.StatusUnauthorized, plainText, "unauthorized\n")
	}
	check("wrong session token", call(ctx, http.MethodPost, "Bearer "+mcptest.Grant(hn.host, "another-session"), "", "", "", ""), http.StatusUnauthorized, plainText, "unauthorized\n")
	check("cross-origin", call(ctx, http.MethodGet, authorization, "", "", "https://elsewhere.example", ""), http.StatusForbidden, plainText, "invalid Origin\n")
	check("GET missing session", call(ctx, http.MethodGet, authorization, "", "text/event-stream", "", ""), http.StatusBadRequest, plainText, "Mcp-Session-Id required\n")
	check("DELETE missing session", call(ctx, http.MethodDelete, authorization, "", "", "", ""), http.StatusBadRequest, plainText, "Mcp-Session-Id required\n")
	check("unknown malformed session", call(ctx, http.MethodGet, authorization, "invalid session", "text/event-stream", "", ""), http.StatusNotFound, plainText, "MCP session not found\n")

	init := call(ctx, http.MethodPost, authorization, "", "", "", `{"jsonrpc":"2.0","id":"initialize","method":"initialize"}`)
	session := init.Header().Get(sessionHeader)
	if _, err := uuid.Parse(session); err != nil {
		t.Fatalf("initialize did not set a session UUID: %q", session)
	}
	contract.record("initialize", init, http.StatusOK)
	contract.record("sessionless_ping", call(ctx, http.MethodPost, authorization, "", "", "", `{"jsonrpc":"2.0","id":1,"method":"ping"}`), http.StatusOK)
	contract.record("unknown_method", call(ctx, http.MethodPost, authorization, session, "", "", `{"jsonrpc":"2.0","id":2,"method":"unknown"}`), http.StatusOK)
	contract.record("parse_error", call(ctx, http.MethodPost, authorization, session, "", "", "{"), http.StatusBadRequest)
	check("notification", call(ctx, http.MethodPost, authorization, session, "", "", `{"jsonrpc":"2.0","method":"notifications/initialized"}`), http.StatusAccepted, "", "")
	check("unacceptable stream", call(ctx, http.MethodGet, authorization, session, "application/json", "", ""), http.StatusNotAcceptable, plainText, "Accept: text/event-stream required\n")

	// A cancelled request still writes and flushes the initial response headers,
	// allowing the contract to be checked without waiting for a heartbeat.
	streamCtx, cancel := context.WithCancel(ctx)
	cancel()
	stream := call(streamCtx, http.MethodGet, authorization, session, "text/event-stream", "", "")
	check("event stream", stream, http.StatusOK, "text/event-stream", "")
	if !stream.Flushed || stream.Header().Get("Cache-Control") != "no-cache" || stream.Header().Get("X-Accel-Buffering") != "no" {
		t.Fatalf("unexpected stream headers: %v (flushed = %v)", stream.Header(), stream.Flushed)
	}
	check("delete session", call(ctx, http.MethodDelete, authorization, session, "", "", ""), http.StatusOK, "", "")
	check("delete absent session", call(ctx, http.MethodDelete, authorization, session, "", "", ""), http.StatusOK, "", "")
	hn.h.MCP = nil
	contract.record("missing_host", call(ctx, http.MethodPost, authorization, "", "", "", ""), http.StatusUnauthorized)
	contract.assertGolden("mcp_session_http_contract.json")
}

func TestPageBridgeScriptHTTPContract(t *testing.T) {
	hn := newHarness(t)
	for _, name := range []string{"preview-pick.js"} {
		t.Run(name, func(t *testing.T) {
			script, err := os.ReadFile(name)
			if err != nil {
				t.Fatal(err)
			}
			w := httptest.NewRecorder()
			hn.r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/"+name, nil))
			if w.Code != http.StatusOK || !bytes.Equal(w.Body.Bytes(), script) {
				t.Fatalf("script response status %d and size %d, want %d and %d bytes", w.Code, w.Body.Len(), http.StatusOK, len(script))
			}
			for key, want := range map[string]string{
				"Content-Type":                 "application/javascript; charset=utf-8",
				"Cache-Control":                "public, max-age=300",
				"Access-Control-Allow-Origin":  "*",
				"Cross-Origin-Resource-Policy": "cross-origin",
			} {
				if got := w.Header().Get(key); got != want {
					t.Errorf("%s = %q, want %q", key, got, want)
				}
			}
		})
	}
}
