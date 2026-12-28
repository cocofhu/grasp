package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"golang.org/x/crypto/ssh"

	"github.com/cocofhu/grasp/link"
)

func transportFixture(t *testing.T, driver string, targets map[int]string) (*GatewayClient, *httptest.Server, *atomic.Int32) {
	t.Helper()
	var channels atomic.Int32
	g, control := testPool(t, "local")
	key := g.apiKey
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	t.Cleanup(cancel)
	guest := link.Agent{Generation: "current", Pool: g.id, Key: link.Issue(key, g.id, "sb-one"), Instance: "sb-one"}
	var pool *testGateway
	control.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+key {
			http.Error(w, "denied", 401)
			return
		}
		switch r.URL.Path {
		case "/api/v1/capabilities":
			_ = json.NewEncoder(w).Encode(GatewayInfo{Driver: driver, Version: 2})
		case "/api/v1/sandboxes/sb-one":
			_ = json.NewEncoder(w).Encode(GWSandbox{ID: "sb-one", WorkspaceDir: "/root/workspace", Status: "running", Labels: map[string]string{gatewayBindingLabel: g.id}, RunnerOnline: pool.Connected(guest.Binding()), RuntimeBinding: guest.Binding()})
		default:
			http.NotFound(w, r)
		}
	})
	pool = startTestGateway(t, control, g.apiKey, func() *link.Agent { return &guest })
	guest.RootCA = pool.ca
	if err := g.WaitTransportReady(ctx); err != nil {
		t.Fatal(err)
	}
	go func() {
		_ = guest.Run(ctx, pool.endpoint, func(ctx context.Context, l net.Listener) {
			for {
				c, err := l.Accept()
				if err != nil {
					return
				}
				go func() {
					defer func() { _ = c.Close() }()
					_ = link.ServeService(c, func(t link.OpenRequest) (func(net.Conn), func(), error) {
						port := map[link.Service]int{link.Session: 8765, link.SSH: 22, link.IDE: 8744, link.Desktop: 6080, link.Browser: 9222, link.Application: int(t.Port)}[t.Service]
						conn, err := net.DialTimeout("tcp", targets[port], time.Second)
						if err != nil {
							return nil, nil, err
						}
						channels.Add(1)
						return func(stream net.Conn) { link.Relay(ctx, stream, conn) }, func() { _ = conn.Close() }, nil
					})
				}()
			}
		}, nil)
	}()
	for !pool.Connected(guest.Binding()) {
		if ctx.Err() != nil {
			t.Fatal("runtime unavailable")
		}
		time.Sleep(time.Millisecond)
	}
	return g, control, &channels
}

func TestRuntimeHTTPWebSocketCDPAndPreview(t *testing.T) {
	for _, backend := range []string{"docker", "kubernetes", "e2b"} {
		t.Run(backend, func(t *testing.T) {
			g, channels, keyLeaked := runtimeTestServer(t, backend)
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			sb := runtimeSandbox(t, ctx, g)
			client := &http.Client{Timeout: 5 * time.Second}
			defer client.CloseIdleConnections()
			checkRuntimeHTTPAndWS(t, ctx, g, sb, client)
			checkRuntimeCDP(t, ctx, g, sb)
			checkRuntimePreview(t, ctx, g, client, channels, keyLeaked)
		})
	}
}

func runtimeTestServer(t *testing.T, backend string) (*GatewayClient, *atomic.Int32, *atomic.Bool) {
	t.Helper()
	keyLeaked := new(atomic.Bool)
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			keyLeaked.Store(true)
		}
		if r.URL.Path == "/json/version" {
			_ = json.NewEncoder(w).Encode(map[string]string{"webSocketDebuggerUrl": "ws://192.0.2.200:9222/devtools/browser/retained"})
			return
		}
		if websocket.IsWebSocketUpgrade(r) {
			headers := http.Header{"X-Target-Path": {r.URL.Path}}
			ws, err := (&websocket.Upgrader{}).Upgrade(w, r, headers)
			if err != nil {
				return
			}
			defer func() { _ = ws.Close() }()
			for {
				kind, data, err := ws.ReadMessage()
				if err != nil {
					return
				}
				if ws.WriteMessage(kind, data) != nil {
					return
				}
			}
		}
		w.Header().Set("X-Target-Cookie", r.Header.Get("Cookie"))
		if r.Method == http.MethodPost {
			body, _ := io.ReadAll(r.Body)
			_, _ = w.Write(body)
		} else {
			_, _ = io.WriteString(w, "retained-workspace")
		}
	}))
	t.Cleanup(target.Close)
	targets := map[int]string{}
	for _, port := range []int{8765, 9222, 5173} {
		targets[port] = strings.TrimPrefix(target.URL, "http://")
	}
	// Separate upstreams so routing IDE and desktop to each other's echo
	// server cannot pass the HTTP and WebSocket payload checks.
	for port, service := range map[int]string{8744: "ide", 6080: "desktop"} {
		upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Host != service+".invalid" {
				t.Errorf("%s reached the %s service", r.Host, service)
			}
			target.Config.Handler.ServeHTTP(w, r)
		}))
		t.Cleanup(upstream.Close)
		targets[port] = upstream.Listener.Addr().String()
	}
	g, _, channels := transportFixture(t, backend, targets)
	return g, channels, keyLeaked
}

func runtimeSandbox(t *testing.T, ctx context.Context, g *GatewayClient) *GWSandbox {
	t.Helper()
	if err := g.WaitTransportReady(ctx); err != nil {
		t.Fatal(err)
	}
	sb, err := g.Get(ctx, qualifiedGatewayID("local", "sb-one"))
	if err != nil {
		t.Fatal(err)
	}
	return sb
}

func checkRuntimeHTTPAndWS(t *testing.T, ctx context.Context, g *GatewayClient, sb *GWSandbox, httpClient *http.Client) {
	t.Helper()
	payload := bytes.Repeat([]byte{0, 1, 2, 255}, 40_000)
	mgr := NewManager(g, ManagerOptions{InstallationID: testInstallationID})
	handle, err := mgr.sandboxFromGW(sb)
	if err != nil || handle.IDE == nil || sb.Endpoint("ide") != "" || sb.Endpoint("novnc") != "" {
		t.Fatal("expected IDE and desktop streams without adapters", err, sb.Endpoints)
	}
	for _, key := range []string{"session", "ide", "desktop"} {
		addr := sb.Endpoint(key)
		client, dialer := httpClient, websocket.DefaultDialer
		if key != "session" {
			addr = key + ".invalid"
			dial := func(ctx context.Context, _, _ string) (net.Conn, error) {
				if key == "ide" {
					return handle.IDE(ctx)
				}
				return mgr.OpenDesktop(ctx, sb.ID, sb.RuntimeBinding)
			}
			client = &http.Client{Timeout: httpClient.Timeout, Transport: &http.Transport{DialContext: dial, DisableKeepAlives: true}}
			dialer = &websocket.Dialer{NetDialContext: dial}
		} else if !strings.HasPrefix(addr, "127.0.0.1:") || addr == "192.0.2.200:40000" {
			t.Fatalf("not adapted: %s", addr)
		}
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+addr+"/api/events", bytes.NewReader(payload))
		req.Header.Set("Cookie", "agentchat_session=retained")
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if err != nil || !bytes.Equal(body, payload) || resp.Header.Get("X-Target-Cookie") != "agentchat_session=retained" {
			t.Fatalf("%s HTTP body/cookie changed: status=%d bytes=%d cookie=%q err=%v", key, resp.StatusCode, len(body), resp.Header.Get("X-Target-Cookie"), err)
		}
		wsPath := "/websocket"
		if key == "session" {
			wsPath = "/ws"
		}
		ws, upgrade, err := dialer.DialContext(ctx, "ws://"+addr+wsPath, nil)
		if err != nil {
			t.Fatal(err)
		}
		if got := upgrade.Header.Get("X-Target-Path"); key == "session" && got != "/ws" {
			t.Errorf("session WS path = %q, want /ws", got)
		}
		if err := ws.WriteMessage(websocket.BinaryMessage, payload); err != nil {
			t.Fatal(err)
		}
		kind, body, err := ws.ReadMessage()
		_ = ws.Close()
		if err != nil || kind != websocket.BinaryMessage || !bytes.Equal(body, payload) {
			t.Fatalf("%s WS data changed: %v", key, err)
		}
	}
}

func checkRuntimeCDP(t *testing.T, ctx context.Context, g *GatewayClient, sb *GWSandbox) {
	t.Helper()
	mgr := &Manager{gw: g}
	binding, err := mgr.Desktop(ctx, sb.ID)
	if err != nil || binding != sb.RuntimeBinding || sb.Endpoint("cdp") != "" {
		t.Fatalf("invalid desktop launch: %v %v", sb.Endpoints, err)
	}
	open := func(ctx context.Context, _, _ string) (net.Conn, error) {
		return mgr.OpenBrowser(ctx, sb.ID, binding)
	}
	client := &http.Client{Transport: &http.Transport{DialContext: open, DisableKeepAlives: true}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:9222/json/version", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var v struct{ WebSocketDebuggerURL string }
	if err := json.NewDecoder(resp.Body).Decode(&v); err != nil || v.WebSocketDebuggerURL != "ws://192.0.2.200:9222/devtools/browser/retained" {
		t.Fatalf("CDP discovery: %q %v", v.WebSocketDebuggerURL, err)
	}
	dialer := websocket.Dialer{NetDialContext: open}
	ws, upgrade, err := dialer.DialContext(ctx, "ws://127.0.0.1:9222/devtools/browser/retained", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ws.Close() }()
	if upgrade.Header.Get("X-Target-Path") != "/devtools/browser/retained" {
		t.Fatal("CDP upgrade escaped the gateway")
	}
}

func checkRuntimePreview(t *testing.T, ctx context.Context, g *GatewayClient, httpClient *http.Client, channels *atomic.Int32, keyLeaked *atomic.Bool) {
	t.Helper()
	mgr := NewManager(g, ManagerOptions{InstallationID: testInstallationID})
	before := channels.Load()
	id := qualifiedGatewayID("local", "sb-one")
	preview, err := mgr.ApplicationDialer(ctx, id, 5173)
	if err != nil {
		t.Fatal(err)
	}
	second, err := mgr.ApplicationDialer(ctx, id, 5173)
	if err != nil || channels.Load() != before {
		t.Fatalf("application opened before dial: %v", err)
	}
	client := &http.Client{Timeout: httpClient.Timeout, Transport: &http.Transport{
		DisableKeepAlives: true,
		DialContext:       func(ctx context.Context, _, _ string) (net.Conn, error) { return preview(ctx) },
	}}
	resp, err := client.Get("http://127.0.0.1:5173")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if string(body) != "retained-workspace" || keyLeaked.Load() || channels.Load() < 8 {
		t.Fatalf("transport changed application behavior: body=%s leaked=%t channels=%d", body, keyLeaked.Load(), channels.Load())
	}
	if channels.Load() != before+1 {
		t.Fatal("expected one application stream")
	}
	if err := g.Destroy(ctx, qualifiedGatewayID("local", "sb-one")); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	if conn, err := second(ctx); err == nil {
		_ = conn.Close()
		t.Fatal("destroy retained the application dialer")
	}
}

func TestRuntimeSSHInputOutputAndExitStatus(t *testing.T) {
	output := bytes.Repeat([]byte{0, 1, 255, 'a'}, 32_000)
	sb := startSSHOutputServer(t, func(channel ssh.Channel, command string, input []byte) uint32 {
		if string(input) != "retained-file-contents" || !strings.Contains(command, "bash") {
			return 90
		}
		_, _ = channel.Write(output)
		_, _ = io.WriteString(channel.Stderr(), "stderr-retained")
		return 7
	})
	command, _ := newSafeCmd("bash", "-s")
	got, err := sb.creds().runInput(context.Background(), 5*time.Second, command, strings.NewReader("retained-file-contents"))
	var exit *ssh.ExitError
	// The two SSH channels can be read in either order. Preserve all bytes
	// without assuming stderr cannot land between two stdout packets.
	stdout := bytes.Replace(got, []byte("stderr-retained"), nil, 1)
	if !errors.As(err, &exit) || exit.ExitStatus() != 7 || !bytes.Equal(stdout, output) || !bytes.Contains(got, []byte("stderr-retained")) {
		t.Fatalf("SSH streams or exit lost: bytes=%d err=%v", len(got), err)
	}
}

func TestRuntimeTCPHalfCloseAndCancellation(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	done := make(chan struct{})
	go func() {
		defer close(done)
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		body, _ := io.ReadAll(conn)
		_, _ = conn.Write(append([]byte("after-stdin-eof:"), body...))
	}()
	g, _, _ := transportFixture(t, "docker", map[int]string{8765: ln.Addr().String()})
	sb, err := g.Get(context.Background(), qualifiedGatewayID("local", "sb-one"))
	if err != nil {
		t.Fatal(err)
	}
	conn, err := net.DialTimeout("tcp", sb.Endpoint("session"), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	_, _ = io.WriteString(conn, "retained")
	_ = conn.(*net.TCPConn).CloseWrite()
	body, err := io.ReadAll(conn)
	_ = conn.Close()
	if err != nil || string(body) != "after-stdin-eof:retained" {
		t.Fatalf("half-close truncated output: %q %v", body, err)
	}
	<-done
	if err := g.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := g.bridge.listenSession("sb-one", "closed"); err == nil {
		t.Fatal("closed bridge accepted endpoint")
	}
}

func TestRunnerDiscoveryAndProfileFailClosed(t *testing.T) {
	g := offlinePool(t)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if g.WaitTransportReady(ctx) == nil {
		t.Fatal("disconnected pool ready")
	}
	g.profile = "unknown"
	if _, err := g.Create(ctx, GWCreateRequest{}); err == nil || GatewayRecordMissing(err) {
		t.Fatal("unavailable pool mistaken for missing allocation")
	}
}

func TestRuntimeClosesActiveConnections(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	accepted, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		close(accepted)
		_, _ = io.Copy(io.Discard, conn)
	}()
	g, _, _ := transportFixture(t, "docker", map[int]string{8765: ln.Addr().String()})
	sb, err := g.Get(context.Background(), qualifiedGatewayID("local", "sb-one"))
	if err != nil {
		t.Fatal(err)
	}
	conn, err := net.DialTimeout("tcp", sb.Endpoint("session"), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	select {
	case <-accepted:
	case <-time.After(2 * time.Second):
		t.Fatal("channel never connected")
	}
	closed := make(chan struct{})
	go func() { _ = g.Close(); close(closed) }()
	select {
	case <-closed:
	case <-time.After(2 * time.Second):
		t.Fatal("shutdown retained an active channel")
	}
	select {
	case <-stopped:
	case <-time.After(2 * time.Second):
		t.Fatal("shutdown retained the provider socket")
	}
}
