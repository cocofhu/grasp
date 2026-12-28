package browser

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func loopbackBrowser(addr string) browserDialer {
	return func(ctx context.Context) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", addr)
	}
}

// Chromium requires an IP or localhost Host even when the gateway is dialed
// by service DNS. Discovery may return a loopback or an internal address.
func hiddenTargetProbeMux(t *testing.T) *http.ServeMux {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/json/version", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackCDPHost(r.Host) {
			t.Errorf("discovery Host = %q", r.Host)
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"webSocketDebuggerUrl": "ws://127.0.0.1:1/devtools/browser/test"})
	})
	mux.HandleFunc("/devtools/browser/test", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackCDPHost(r.Host) {
			t.Errorf("WebSocket Host = %q", r.Host)
		}
		upgrader := websocket.Upgrader{}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close()
		var cmd struct {
			ID     int
			Method string
			Params struct {
				URL                string
				Background, Hidden bool
			}
		}
		if err := conn.ReadJSON(&cmd); err != nil || cmd.Method != "Target.createTarget" ||
			cmd.Params.URL != "about:blank" || !cmd.Params.Hidden || !cmd.Params.Background {
			t.Errorf("unexpected readiness command: %+v, %v", cmd, err)
			return
		}
		_ = conn.WriteJSON(map[string]any{"id": cmd.ID, "result": map[string]string{"targetId": "probe"}})
	})
	return mux
}

func TestProbeTabCreateUsesLoopbackHostHeader(t *testing.T) {
	srv := httptest.NewServer(hiddenTargetProbeMux(t))
	t.Cleanup(srv.Close)

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if !loopbackBrowser(srv.Listener.Addr().String()).probeTabCreate(ctx) {
		t.Fatal("background target probe failed")
	}
}

func TestProbeTabCreateRejectsDNSHostWithoutRewrite(t *testing.T) {
	// Document the Chrome failure mode we are guarding against: if Host stays
	// as Service DNS, /json/version returns 500 and readiness fails.
	mux := http.NewServeMux()
	mux.HandleFunc("/json/version", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackCDPHost(r.Host) {
			http.Error(w, "Host header is specified and is not an IP address or localhost.", http.StatusInternalServerError)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"id": "x"})
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	ctx := context.Background()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/json/version", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = "sbx-x.sandbox-gateway.svc.cluster.local:9222"
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusInternalServerError {
		t.Fatalf("status=%d want 500 for DNS Host", resp.StatusCode)
	}

	// With rewrite, same server accepts.
	req2, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/json/version", nil)
	if err != nil {
		t.Fatal(err)
	}
	req2.Host = cdpHost
	resp2, err := http.DefaultClient.Do(req2)
	if err != nil {
		t.Fatal(err)
	}
	defer resp2.Body.Close()
	if resp2.StatusCode != http.StatusOK {
		t.Fatalf("status=%d want 200 after Host rewrite", resp2.StatusCode)
	}
}

func isLoopbackCDPHost(hostport string) bool {
	h, _, err := net.SplitHostPort(hostport)
	if err != nil {
		h = hostport
	}
	return h == "127.0.0.1" || h == "::1" || h == "localhost"
}

func TestDiscoveryRejectsRedirectsAndNonBrowserPaths(t *testing.T) {
	for _, raw := range []string{
		"redirect", "ws://host/devtools/page/id", "ws://host/devtools/browser/",
		"ws://host/devtools/browser/..", "ws://host/devtools/browser/id/other",
		"ws://host/devtools/browser/%2F", "ws://host/devtools/browser/id?port=22",
		"ws://host/devtools/browser/id#target", "ws://user@host/devtools/browser/id",
		"http://host/devtools/browser/id",
	} {
		t.Run(raw, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.RequestURI != "/json/version" {
					t.Errorf("followed unexpected path %q", r.RequestURI)
				}
				if raw == "redirect" {
					http.Redirect(w, r, "/unexpected", http.StatusFound)
					return
				}
				_ = json.NewEncoder(w).Encode(map[string]string{"webSocketDebuggerUrl": raw})
			}))
			t.Cleanup(srv.Close)
			dial := loopbackBrowser(srv.Listener.Addr().String())
			if _, err := dial.discover(t.Context()); err == nil {
				t.Fatal("unrestricted target accepted")
			}
		})
	}
}

func TestBrowserCancellationClosesPendingStream(t *testing.T) {
	for _, phase := range []string{"discovery", "upgrade", "rod"} {
		t.Run(phase, func(t *testing.T) {
			entered, left := make(chan struct{}), make(chan struct{})
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if phase != "discovery" && r.URL.Path == "/json/version" {
					_ = json.NewEncoder(w).Encode(map[string]string{"webSocketDebuggerUrl": "ws://ignored/devtools/browser/id"})
					return
				}
				defer close(left)
				if phase != "rod" {
					close(entered)
					<-r.Context().Done()
					return
				}
				conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
				if err != nil {
					t.Error(err)
					return
				}
				defer func() { _ = conn.Close() }()
				_, _, _ = conn.ReadMessage()
				close(entered)
				_, _, _ = conn.ReadMessage()
			}))
			t.Cleanup(server.Close)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			done := make(chan error, 1)
			go func() {
				_, err := dialRod(ctx, loopbackBrowser(server.Listener.Addr().String()))
				done <- err
			}()
			select {
			case <-entered:
			case <-time.After(3 * time.Second):
				t.Fatal("connection did not reach peer")
			}
			cancel()
			select {
			case err := <-done:
				if err == nil {
					t.Fatal("cancelled dial succeeded")
				}
			case <-time.After(3 * time.Second):
				t.Fatal("pending dial not interrupted")
			}
			select {
			case <-left:
			case <-time.After(3 * time.Second):
				t.Fatal("cancelled stream retained")
			}
		})
	}
}
