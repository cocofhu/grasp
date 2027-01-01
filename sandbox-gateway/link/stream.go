package link

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/tls"
	"errors"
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
	StreamSuffix     = "/stream"
	ForwardSuffix    = StreamSuffix + "/forward"
	OperationHeader  = "Grasp-Operation"
	OwnerHeader      = "Grasp-Owner"
	ConnectionHeader = "Grasp-Connection"
	resultHeader     = "Grasp-Result"
	BindingHeader    = "Grasp-Binding"
	serviceHeader    = "Grasp-Service"
	portHeader       = "Grasp-Port"
	upgrade          = "grasp-service"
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
	return dial(ctx, transport, url, key, binding, OpenRequest{Target: target, Operation: rand.Text()}, "", "")
}

// DialForward uses a fresh socket for exactly one POST. Never redirect,
// retry a lost upgrade, or copy arbitrary headers from the incoming request.
func DialForward(ctx context.Context, transport *http.Transport, url, key, binding string, open OpenRequest, pool, owner string) (net.Conn, error) {
	if !open.valid() || pool == "" || owner == "" {
		return nil, ErrService
	}
	return dial(ctx, transport, url, key, binding, open, pool, owner)
}

func dial(ctx context.Context, transport *http.Transport, url, key, binding string, target OpenRequest, pool, owner string) (net.Conn, error) {
	if binding == "" || !target.Valid() {
		return nil, ErrService
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, nil)
	if err != nil {
		return nil, err
	}
	SetRequestID(req)
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", upgrade)
	req.Header.Set(BindingHeader, binding)
	req.Header.Set(OperationHeader, target.Operation)
	if owner != "" {
		req.Header.Set(PoolHeader, pool)
		req.Header.Set(OwnerHeader, owner)
		req.Header.Set(ConnectionHeader, target.Connection)
	}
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
		return nil, ErrOutcomeUnknown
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
		return nil, ErrOutcomeUnknown
	}
	reader := bufio.NewReader(c)
	resp, err := http.ReadResponse(reader, req)
	if err != nil {
		return nil, ErrOutcomeUnknown
	}
	switch resp.StatusCode {
	case http.StatusSwitchingProtocols:
		if resp.Header.Get("Upgrade") == upgrade {
			return bufferedConn{c, reader}, nil
		}
	case http.StatusConflict:
		if resp.Header.Get(resultHeader) == "relocate" {
			return nil, ErrRelocate
		}
	case http.StatusServiceUnavailable:
		if resp.Header.Get(resultHeader) == "offline" {
			return nil, ErrOffline
		}
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusBadRequest, http.StatusUnprocessableEntity:
		return nil, ErrService
	}
	return nil, ErrOutcomeUnknown
}

// Only an explicit, pre-dispatch mismatch signals that relocation is safe.
func StreamError(w http.ResponseWriter, err error) {
	status, result := http.StatusBadGateway, "unknown"
	switch {
	case errors.Is(err, ErrRelocate):
		status, result = http.StatusConflict, "relocate"
	case errors.Is(err, ErrOffline):
		status, result = http.StatusServiceUnavailable, "offline"
	case errors.Is(err, ErrService):
		status, result = http.StatusUnprocessableEntity, "unavailable"
	}
	w.Header().Set(resultHeader, result)
	http.Error(w, result, status)
}

func validUpgrade(req *http.Request, binding string) bool {
	for _, key := range []string{BindingHeader, serviceHeader, portHeader, OperationHeader, "Connection", "Upgrade"} {
		if len(req.Header.Values(key)) != 1 {
			return false
		}
	}
	return req.Method == http.MethodPost && req.Header.Get("Upgrade") == upgrade &&
		strings.EqualFold(req.Header.Get("Connection"), "upgrade") && req.ContentLength == 0 &&
		req.Header.Get("Origin") == "" && req.URL.RawQuery == "" && !req.URL.ForceQuery &&
		binding != "" && req.Header.Get(BindingHeader) == binding
}

// ServeStream runs after control authentication and allocation validation.
func ServeStream(lifetime context.Context, w http.ResponseWriter, req *http.Request, binding string, open func(OpenRequest) (net.Conn, error)) {
	_ = ServeObservedStream(lifetime, w, req, binding, open, nil)
}

// ServeObservedStream reports the completed upgrade before entering relay.
// The return value describes the handshake or relay and never changes the wire response.
func ServeObservedStream(lifetime context.Context, w http.ResponseWriter, req *http.Request, binding string, open func(OpenRequest) (net.Conn, error), upgraded func()) error {
	kind, e1 := strconv.ParseUint(req.Header.Get(serviceHeader), 10, 8)
	port, e2 := strconv.ParseUint(req.Header.Get(portHeader), 10, 16)
	t := Target{Service: Service(kind), Port: uint16(port)}
	operation := req.Header.Get(OperationHeader)
	if e1 != nil || e2 != nil || !t.Valid() || !validID(operation) || !validUpgrade(req, binding) {
		http.Error(w, "invalid stream", http.StatusBadRequest)
		return ErrService
	}
	stream, err := open(OpenRequest{Target: t, Operation: operation})
	if err != nil {
		StreamError(w, err)
		return err
	}
	defer func() { _ = stream.Close() }()
	c, rw, err := http.NewResponseController(w).Hijack()
	if err != nil {
		return err
	}
	defer func() { _ = c.Close() }()
	if _, err = fmt.Fprintf(c, "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: %s\r\n\r\n", upgrade); err != nil {
		return err
	}
	// Reading a TCP FIN cancels net/http's request context even after
	// hijack. Drain until EOF or Gateway shutdown, including remote relays.
	if upgraded != nil {
		upgraded()
	}
	return relay(lifetime, bufferedConn{c, rw.Reader}, stream)
}
