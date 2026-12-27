package link

import (
	"bufio"
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Each private HTTP upgrade carries one named service for one launch.
// Neither the browser nor the Runner receives the pool credential.
const (
	StreamSuffix  = "/stream"
	BindingHeader = "Grasp-Binding"
	serviceHeader = "Grasp-Service"
	portHeader    = "Grasp-Port"
	upgrade       = "grasp-service"
)

type bufferedConn struct {
	net.Conn
	reader *bufio.Reader
}

func (c bufferedConn) Read(p []byte) (int, error) { return c.reader.Read(p) }
func (c bufferedConn) CloseWrite() error {
	if w, ok := c.Conn.(interface{ CloseWrite() error }); ok {
		return w.CloseWrite()
	}
	return c.Close()
}

// DialService uses the pool's direct dialer and private roots. Take ownership
// of the HTTP/1.1 socket to preserve half-closes, deadlines and buffered data.
func DialService(ctx context.Context, transport *http.Transport, url, key, binding string, target Target) (net.Conn, error) {
	if binding == "" || !target.Valid() {
		return nil, ErrService
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", upgrade)
	req.Header.Set(BindingHeader, binding)
	req.Header.Set(serviceHeader, strconv.Itoa(int(target.Service)))
	req.Header.Set(portHeader, strconv.Itoa(int(target.Port)))
	dial, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	conn, err := dialControl(dial, transport, req)
	if err != nil {
		return nil, err
	}
	stop := context.AfterFunc(dial, func() { _ = conn.Close() })
	stream, err := exchange(conn, req)
	if !stop() || err != nil {
		_ = conn.Close()
		if err != nil {
			return nil, err
		}
		return nil, dial.Err()
	}
	return stream, nil
}

func dialControl(ctx context.Context, tr *http.Transport, req *http.Request) (net.Conn, error) {
	u := req.URL
	if u.Scheme != "https" && u.Scheme != "http" {
		return nil, ErrService
	}
	port := u.Port()
	if port == "" {
		port = u.Scheme
	}
	c, err := tr.DialContext(ctx, "tcp", net.JoinHostPort(u.Hostname(), port))
	if err != nil || u.Scheme == "http" {
		return c, err
	}
	cfg := &tls.Config{MinVersion: tls.VersionTLS12}
	if tr.TLSClientConfig != nil {
		cfg = tr.TLSClientConfig.Clone()
	}
	cfg.ServerName = u.Hostname()
	secure := tls.Client(c, cfg)
	if err := secure.HandshakeContext(ctx); err != nil {
		_ = c.Close()
		return nil, err
	}
	return secure, nil
}

func exchange(c net.Conn, req *http.Request) (net.Conn, error) {
	if err := req.Write(c); err != nil {
		return nil, err
	}
	reader := bufio.NewReader(c)
	resp, err := http.ReadResponse(reader, req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusSwitchingProtocols || resp.Header.Get("Upgrade") != upgrade {
		return nil, ErrOffline
	}
	return bufferedConn{c, reader}, nil
}

// ServeStream runs after control authentication and allocation validation.
func (r *Registry) ServeStream(w http.ResponseWriter, req *http.Request, binding string) {
	kind, e1 := strconv.ParseUint(req.Header.Get(serviceHeader), 10, 8)
	port, e2 := strconv.ParseUint(req.Header.Get(portHeader), 10, 16)
	t := Target{Service: Service(kind), Port: uint16(port)}
	if e1 != nil || e2 != nil || !t.Valid() || req.Method != http.MethodPost || req.Header.Get("Upgrade") != upgrade || !strings.EqualFold(req.Header.Get("Connection"), "upgrade") || req.ContentLength != 0 || req.Header.Get("Origin") != "" || req.URL.RawQuery != "" || binding == "" || req.Header.Get(BindingHeader) != binding {
		http.Error(w, "invalid stream", http.StatusBadRequest)
		return
	}
	stream, err := r.Request(req.Context(), binding, t)
	if err != nil {
		http.Error(w, "offline", http.StatusServiceUnavailable)
		return
	}
	defer func() { _ = stream.Close() }()
	c, rw, err := http.NewResponseController(w).Hijack()
	if err != nil {
		return
	}
	defer func() { _ = c.Close() }()
	if _, err = fmt.Fprintf(c, "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: %s\r\n\r\n", upgrade); err != nil {
		return
	}
	// Reading a TCP FIN cancels net/http's request context even after
	// hijack. Drain the other direction until EOF or registry shutdown.
	Relay(context.WithoutCancel(req.Context()), bufferedConn{c, rw.Reader}, stream)
}
