package handlers_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/plugintest"
	auth "github.com/cocofhu/grasp/plugins/identity/accounts/httpapi"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

func TestM4SandboxTerminalHandshakeContract(t *testing.T) {
	hn := newHarness(t)
	badID := hn.do(http.MethodGet, "/api/sandboxes/unparseable/terminal", nil)
	if badID.Code != http.StatusBadRequest {
		t.Fatalf("invalid terminal record: %d", badID.Code)
	}
	server := httptest.NewServer(hn.r)
	t.Cleanup(server.Close)
	conn, response, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+"/api/sandboxes/531/terminal", hn.wsHeader())
	if err == nil {
		_ = conn.Close()
		t.Fatal("upgraded terminal before verifying ownership")
	}
	if response == nil || response.StatusCode != http.StatusNotFound {
		t.Fatalf("missing terminal: %v", response)
	}
}

func TestM4SandboxBundleAndDesktopAuthenticationContracts(t *testing.T) {
	hn := newHarness(t)
	for _, route := range []string{"/sandbox-vnc/531/ws", "/sandbox-audio/531/ws"} {
		w := httptest.NewRecorder()
		hn.r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, route, nil))
		if route == "/sandbox-audio/531/ws" || !plugintest.Selected("desktop-browser") {
			assertDesktopRouteAbsent(t, w, route)
			continue
		}
		if w.Code != http.StatusUnauthorized || !strings.Contains(w.Body.String(), `"code":"authentication_required"`) {
			t.Fatalf("anonymous %s: status=%d body=%q", route, w.Code, w.Body.String())
		}
	}
	payload := []byte("m4-config-home-fixture\n")
	id, token, reader := publishHTTPBundle(t, hn, payload)
	for _, method := range []string{http.MethodGet, http.MethodHead} {
		req := httptest.NewRequest(method, "/internal/bootstrap/"+id, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		reader.ServeHTTP(w, req)
		want := string(payload)
		if method == http.MethodHead {
			want = ""
		}
		if w.Code != http.StatusOK || w.Body.String() != want || w.Header().Get("Content-Type") != "application/gzip" ||
			w.Header().Get("Content-Length") != strconv.Itoa(len(payload)) || w.Header().Get("Content-Disposition") != `attachment; filename="config-home.tgz"` {
			t.Fatalf("%s config bundle: status=%d headers=%v body=%q", method, w.Code, w.Header(), w.Body.String())
		}
	}
	w := httptest.NewRecorder()
	reader.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/internal/bootstrap/"+id, nil))
	if w.Code != http.StatusUnauthorized || w.Header().Get("Content-Type") != "text/plain; charset=utf-8" || w.Body.String() != "unauthorized\n" {
		t.Fatalf("anonymous config bundle: status=%d headers=%v body=%q", w.Code, w.Header(), w.Body.String())
	}
}

func TestM4SandboxProxyStandardMethodsContract(t *testing.T) {
	hn := newHarness(t)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Transport-Method", r.Method)
		w.Header().Set("X-Transport-URI", r.URL.RequestURI())
		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(http.StatusAccepted)
		_, _ = io.WriteString(w, "upstream fixture\n")
	}))
	t.Cleanup(upstream.Close)
	address := upstream.Listener.Addr().String()
	const name = "m4-transport-proxy"
	hn.fg.RuntimeBinding = "launch-" + name
	hn.fg.Seed(name)
	hn.fg.SetEndpoints(name, map[string]string{"session": address})
	hn.fg.ServeIDE(name, address)
	seedM4HTTPRows(t, hn, &sandboxschema.Sandbox{
		ID: 532, ProjectID: "project-532", ProjectOwner: "admin", Name: sandboxtest.LocalID(name),
		Status: sandboxstate.SandboxStatusRunning, SupportsIDE: true, SupportsACP: true,
	})
	server := httptest.NewServer(hn.r)
	t.Cleanup(server.Close)
	client := server.Client()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	const suffix = "/nested/resource?q=a%2Fb"
	prefix := "/sandbox/532"

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+prefix+suffix, nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if location := response.Header.Get("Location"); response.StatusCode != http.StatusFound || location != "/login?redirect="+url.QueryEscape(prefix+suffix) {
		t.Fatalf("anonymous sandbox proxy: status=%d location=%q", response.StatusCode, location)
	}
	assertSandboxProxyMethods(t, ctx, client, server.URL, prefix, suffix, hn.cookie)
	for _, path := range []string{"/", "/ws", "/api/chats", "/api/desktop/clipboard"} {
		if resp := hn.do(http.MethodGet, "/sandbox-bridge/532"+path, nil); resp.Code != http.StatusNotFound {
			t.Fatalf("unexpected unbound sandbox route %s: %d", path, resp.Code)
		}
	}
}

func assertSandboxProxyMethods(t *testing.T, ctx context.Context, client *http.Client, serverURL, prefix, suffix, cookie string) {
	t.Helper()
	for _, method := range []string{http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodOptions, http.MethodTrace} {
		req, err := http.NewRequestWithContext(ctx, method, serverURL+prefix+suffix, nil)
		if err != nil {
			t.Fatal(err)
		}
		if method != http.MethodOptions {
			req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: cookie})
		}
		response, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(response.Body)
		_ = response.Body.Close()
		if method == http.MethodOptions {
			if err != nil || response.StatusCode != http.StatusNoContent || response.Header.Get("Access-Control-Allow-Origin") != "*" ||
				response.Header.Get("Access-Control-Allow-Methods") != "GET,POST,PUT,DELETE,OPTIONS" ||
				response.Header.Get("Access-Control-Allow-Headers") != "Content-Type, Authorization" || len(body) != 0 {
				t.Fatalf("OPTIONS %s: status=%d headers=%v body=%q err=%v", prefix, response.StatusCode, response.Header, body, err)
			}
			continue
		}
		want := "upstream fixture\n"
		if method == http.MethodHead {
			want = ""
		}
		if err != nil || response.StatusCode != http.StatusAccepted || response.Header.Get("X-Transport-Method") != method ||
			response.Header.Get("X-Transport-URI") != suffix || string(body) != want {
			t.Fatalf("%s %s: status=%d headers=%v body=%q err=%v", method, prefix, response.StatusCode, response.Header, body, err)
		}
	}
}

func publishHTTPBundle(t *testing.T, hn *harness, payload []byte) (string, string, http.Handler) {
	t.Helper()
	const name = "bundle-fixture"
	seedM4HTTPRows(t, hn, &sandboxschema.Sandbox{Name: name, ProjectID: name, ProjectOwner: "admin"})
	store := sandboxrecords.NewBundles(hn.db, databasetest.S3Bucket(t))
	set, err := store.Publish(t.Context(), name, time.Minute, payload)
	if err != nil {
		t.Fatal(err)
	}
	return set.Refs[0], set.Token, gateway.BundleHandler{Store: store}
}
