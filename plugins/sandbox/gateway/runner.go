package gateway

import (
	"context"
	"crypto/subtle"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/rs/zerolog/log"

	"github.com/cocofhu/grasp/link"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
)

func (g *GatewayClient) configureRunner(clients map[string]*GatewayClient) error {
	for _, p := range clients {
		if p.apiKey == g.apiKey {
			return errors.New("each runner pool needs a distinct credential")
		}
	}
	if len(g.apiKey) > 512 || len(g.apiKey) < 32 || strings.ContainsAny(g.apiKey, " \t\r\n") {
		return errors.New("runner pool requires at least 32 bytes of key material")
	}
	g.http.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	g.control = &link.Registry{}
	g.guests = &link.Registry{}
	if addr := os.Getenv("GRASP_GATEWAY_ADDR"); addr != "" {
		if len(clients) > 0 {
			return errors.New("direct gateway requires one pool per deployment")
		}
		host, port, err := net.SplitHostPort(addr)
		if err != nil || host == "" || port == "" || strings.ContainsAny(host, "/?#@") {
			return errors.New("invalid internal gateway address")
		}
		g.direct = true
		dial := net.Dialer{Timeout: 5 * time.Second}
		g.http.Transport = &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) { return dial.DialContext(ctx, "tcp", addr) }}
		return nil
	}
	// The authority is local to HTTP framing. Dialing never consults DNS,
	// environment proxies, redirects or a previously published port.
	g.http.Transport = &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) { return g.control.Open(ctx, g.id) }}
	return nil
}

// WithMachineLinks keeps machine admission independent of browser sessions.
// Grasp never forwards either registration header to a user-controlled host.
func (g *GatewayClient) WithMachineLinks(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case link.RunnerPath, link.RuntimePath:
			g.registerMachine(w, r)
		default:
			next.ServeHTTP(w, r)
		}
	})
}

func (g *GatewayClient) registerMachine(w http.ResponseWriter, r *http.Request) {
	child := g.runners[r.Header.Get(link.PoolHeader)]
	token, bearer := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	instance := r.Header.Get(link.InstanceHeader)
	if child == nil || child.control == nil || !bearer || len(token) < 32 || len(token) > 512 || r.Header.Get("Origin") != "" || r.URL.RawQuery != "" {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if r.URL.Path == link.RunnerPath {
		if child.direct || instance != "" || subtle.ConstantTimeCompare([]byte(child.apiKey), []byte(token)) != 1 {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		child.control.Serve(w, r, child.id)
		return
	}
	binding, err := child.verifyInstance(r.Context(), instance, token)
	if err != nil {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	child.guests.Serve(w, r, binding)
}

func (g *GatewayClient) verifyInstance(ctx context.Context, id, key string) (string, error) {
	if id == "" || len(id) > 128 || id == "." || id == ".." || strings.ContainsAny(id, "/\\?#%") {
		return "", errors.New("invalid runtime instance")
	}
	identity := link.Agent{Pool: g.id, Instance: id, Key: key}
	if !identity.IssuedBy(g.apiKey) {
		return "", errors.New("invalid runtime credential")
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var sb GWSandbox
	if err := g.requestControl(ctx, http.MethodGet, "/api/v1/sandboxes/"+url.PathEscape(id), nil, &sb); err != nil {
		return "", err
	}
	want := identity.Binding()
	if want == "" || sb.ID != id || sb.Labels[gatewayBindingLabel] != g.id || sb.Status != sandboxstate.SandboxGatewayRunning || subtle.ConstantTimeCompare([]byte(sb.RuntimeBinding), []byte(want)) != 1 {
		return "", errors.New("runtime allocation is not current")
	}
	return want, nil
}

func (g *GatewayClient) waitPeer(ctx context.Context) error {
	if !g.direct && !g.control.Connected(g.id) {
		return link.ErrOffline
	}
	_, err := g.capabilities(ctx)
	return err
}

func (g *GatewayClient) observeRuntime(sb *GWSandbox) error {
	sb.Endpoints = nil
	if sb.Labels[gatewayBindingLabel] != g.id || sb.RuntimeBinding == "" {
		return errors.New("missing runtime allocation")
	}
	if sb.Status == sandboxstate.SandboxGatewayRunning && !g.guests.Connected(sb.RuntimeBinding) {
		sb.RuntimeOffline = true
		sb.Status = sandboxstate.SandboxGatewayCreating
	}
	return nil
}

func (g *GatewayClient) Resolve(sb *GWSandbox, native string) (*GWSandbox, error) {
	if sb.Status != sandboxstate.SandboxGatewayRunning {
		return sb, nil
	}
	g.bridge.retireOffline(native, sb.RuntimeBinding)
	sb.Endpoints = make(map[string]string)
	for name, kind := range map[string]link.Service{"ssh": link.SSH, "session": link.Session, "ide": link.IDE, "cdp": link.Browser, "novnc": link.Desktop} {
		address, err := g.bridge.listen(native, 0, sb.RuntimeBinding, link.Target{Service: kind})
		if err != nil {
			return nil, err
		}
		sb.Endpoints[name] = address
	}
	return sb, nil
}

func (g *GatewayClient) Application(_ context.Context, sb *GWSandbox, port int) (string, error) {
	client, native, err := g.resolveID(sb.ID)
	if err != nil {
		return "", err
	}
	if port <= 0 || port > 65535 || sb.Status != sandboxstate.SandboxGatewayRunning || !client.guests.Connected(sb.RuntimeBinding) {
		return "", link.ErrService
	}
	target := link.Target{Service: link.Application, Port: uint16(port)}
	if !target.Valid() {
		return "", link.ErrService
	}
	return client.bridge.listen(native, port, sb.RuntimeBinding, target)
}

// ServeMachineTLS is for installations without a TLS ingress. The browser
// application is deliberately absent from this listener.
func (g *GatewayClient) ServeMachineTLS(parent *http.Server, addr, dir string) error {
	if addr == "" && dir == "" {
		return nil
	}
	if addr == "" || dir == "" {
		return errors.New("server.link_tls_addr and link_tls_dir must be configured together")
	}
	cert, err := tls.LoadX509KeyPair(filepath.Join(dir, "tls.crt"), filepath.Join(dir, "tls.key"))
	if err != nil {
		return err
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	srv := &http.Server{Handler: g.WithMachineLinks(http.NotFoundHandler()), ReadHeaderTimeout: 10 * time.Second, TLSConfig: &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}}
	parent.RegisterOnShutdown(func() { _ = srv.Close() })
	go func() {
		if err := srv.ServeTLS(ln, "", ""); err != nil && err != http.ErrServerClosed {
			log.Fatal().Err(err).Msg("machine link HTTPS exited")
		}
	}()
	return nil
}
