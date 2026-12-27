package handlers_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

const previewResource = "/assets/hot-reload?x=a%2Bb&x=2&v=17"

func previewEcho(t *testing.T, marker string) string {
	t.Helper()
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "127.0.0.1:5173" {
			t.Errorf("app authority = %q", r.Host)
		}
		prefix := marker + r.RequestURI
		if !websocket.IsWebSocketUpgrade(r) {
			_, _ = io.WriteString(w, prefix)
			return
		}
		conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer func() { _ = conn.Close() }()
		kind, data, err := conn.ReadMessage()
		if err != nil {
			t.Error(err)
			return
		}
		if err := conn.WriteMessage(kind, append([]byte(prefix), data...)); err != nil {
			t.Error(err)
		}
	}))
	t.Cleanup(up.Close)
	return up.Listener.Addr().String()
}

func checkPreviewResource(t *testing.T, server *httptest.Server, host, mount, marker string) {
	t.Helper()
	target := server.URL + mount + previewResource
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, target, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = host
	resp, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil || resp.StatusCode != http.StatusOK || string(body) != marker+previewResource {
		t.Fatalf("resource: %d %q %v", resp.StatusCode, body, err)
	}
	header := http.Header{"Host": {host}, "Origin": {"http://" + host}}
	ws, _, err := websocket.DefaultDialer.DialContext(t.Context(), "ws"+strings.TrimPrefix(target, "http"), header)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ws.Close() }()
	const message = "\u5b9e\u65f6\u66f4\u65b0"
	if err := ws.WriteMessage(websocket.TextMessage, []byte(message)); err != nil {
		t.Fatal(err)
	}
	_ = ws.SetReadDeadline(time.Now().Add(3 * time.Second))
	kind, data, err := ws.ReadMessage()
	if err != nil || kind != websocket.TextMessage || string(data) != marker+previewResource+message {
		t.Fatalf("upgrade: %d %q %v", kind, data, err)
	}
}

func TestPreviewApplicationStreams(t *testing.T) {
	for _, tc := range []struct{ name, base string }{
		{"path", ""}, {"subdomain", "http://apps.localhost:8080"},
	} {
		t.Run(tc.name, func(t *testing.T) { checkPreviewStreams(t, tc.base) })
	}
}

func checkPreviewStreams(t *testing.T, base string) {
	t.Helper()
	hn := newHarness(t)
	first, second := previewEcho(t, "A"), previewEcho(t, "B")
	registerPreviewApp(t, hn, base, first)
	reg, err := hn.h.Preview.ActivePreview("address")
	if err != nil || reg == nil {
		t.Fatal("missing registration", err)
	}
	host, mount := "grasp.localhost", "/preview/address/5173"
	if base != "" {
		direct, err := url.Parse(reg.DirectURL)
		if err != nil || direct.Host == "" {
			t.Fatal("missing subdomain", err)
		}
		host, mount = direct.Host, ""
	}
	server := httptest.NewServer(hn.r)
	defer server.Close()
	for _, marker := range []string{"A", "B"} {
		if marker == "B" {
			hn.fg.SetEndpoints(reg.SandboxName, map[string]string{"5173": second})
		}
		checkPreviewResource(t, server, host, mount, marker)
	}
	// The other port exists on this Runner but has no registration for the chat.
	hn.fg.SetEndpoints(reg.SandboxName, map[string]string{"5174": second})
	if w := serve(hn, httptest.NewRequest(http.MethodGet, "/preview/address/5174/", nil)); w.Code != http.StatusNotFound {
		t.Fatalf("unregistered port: HTTP %d", w.Code)
	}
	wsURL := "ws" + strings.TrimPrefix(server.URL, "http") + "/preview/address/5174/"
	ws, response, err := websocket.DefaultDialer.DialContext(t.Context(), wsURL, nil)
	if ws != nil {
		_ = ws.Close()
		t.Fatal("upgraded an unregistered port")
	}
	if response == nil || response.StatusCode != http.StatusNotFound {
		t.Fatalf("expected HTTP 404 for upgrade, got %v (%v)", response, err)
	}
	_ = response.Body.Close()
}
