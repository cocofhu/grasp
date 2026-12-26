// Package link connects an allocated project Runtime to Grasp.
// Only the Grasp side opens streams. An agent never binds an IP socket.
package link

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/libp2p/go-yamux/v5"
)

const (
	RuntimePath    = "/_grasp/runtime"
	PoolHeader     = "Grasp-Pool"
	InstanceHeader = "Grasp-Instance"
	protocol       = "grasp-stream"
)

var ErrOffline = errors.New("Grasp peer is offline")

func config() *yamux.Config {
	cfg := yamux.DefaultConfig()
	cfg.MaxIncomingStreams = 128
	cfg.AcceptBacklog = 32
	cfg.MaxStreamWindowSize = 1 << 20
	cfg.ConnectionWriteTimeout = 15 * time.Second
	// Yamux refreshes the WebSocket write deadline only after half the
	// timeout has elapsed. Send an idle ping well before expiry so a
	// deadline callback cannot race the first write after a quiet period.
	cfg.KeepAliveInterval = cfg.ConnectionWriteTimeout / 3
	cfg.LogOutput = io.Discard
	return cfg
}

// Agent supplies a single identity to all configured Server replicas.
// The caller must not allow sandbox input to select a Server.
type Agent struct {
	// RootCA is an optional base64-encoded PEM trust bundle for private installations.
	RootCA   string
	client   *http.Client
	Pool     string
	Instance string
	Key      string
}

// RuntimeEndpoint validates a Server origin before the Gateway provisions
// a guest. Only loopback development can use an unencrypted connection.
func RuntimeEndpoint(origin string) (string, error) {
	u, err := url.Parse(origin)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Opaque != "" || strings.ContainsAny(origin, "#") || u.Path != "" && u.Path != "/" {
		return "", errors.New("expected a Grasp Server origin")
	}
	switch {
	case u.Scheme == "https":
		u.Scheme = "wss"
	case u.Scheme == "http" && net.ParseIP(u.Hostname()).IsLoopback():
		u.Scheme = "ws"
	default:
		return "", errors.New("Grasp links require HTTPS outside loopback")
	}
	u.Path = RuntimePath
	return u.String(), nil
}

// Endpoint requires a Runtime identity before opening a connection.
func (a Agent) Endpoint(origin string) (string, error) {
	if a.Key == "" || a.Pool == "" || a.Instance == "" || strings.ContainsAny(a.Pool+a.Instance+a.Key, "\r\n\t ") {
		return "", errors.New("invalid Grasp link identity")
	}
	return RuntimeEndpoint(origin)
}

// Run serves a separate outbound connection to each replica. Disconnected
// replicas back off independently. No request or stream is replayed here.
func (a Agent) Run(ctx context.Context, origins []string, serve func(context.Context, net.Listener), report func(error)) error {
	if len(origins) == 0 {
		return errors.New("no Grasp Server configured")
	}
	client, err := a.httpClient()
	if err != nil {
		return err
	}
	a.client = client
	endpoints := map[string]bool{}
	for _, origin := range origins {
		endpoint, err := a.Endpoint(strings.TrimSpace(origin))
		if err != nil {
			return err
		}
		if endpoints[endpoint] {
			return errors.New("duplicate Grasp Server origin")
		}
		endpoints[endpoint] = true
	}
	var wg sync.WaitGroup
	for endpoint := range endpoints {
		wg.Go(func() {
			delay := 250 * time.Millisecond
			for ctx.Err() == nil {
				start := time.Now()
				err := a.connect(ctx, endpoint, serve)
				if ctx.Err() != nil {
					return
				}
				if report != nil {
					report(err)
				}
				if time.Since(start) > time.Minute {
					delay = 250 * time.Millisecond
				}
				select {
				case <-ctx.Done():
					return
				case <-time.After(delay/2 + rand.N(delay/2)):
				}
				delay = min(delay*2, 15*time.Second)
			}
		})
	}
	wg.Wait()
	return ctx.Err()
}

func (a Agent) connect(ctx context.Context, endpoint string, serve func(context.Context, net.Listener)) error {
	headers := http.Header{}
	headers.Set(PoolHeader, a.Pool)
	headers.Set(InstanceHeader, a.Instance)
	headers.Set("Authorization", "Bearer "+a.Key)
	dialCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	c, res, err := websocket.Dial(dialCtx, endpoint, &websocket.DialOptions{
		Subprotocols: []string{protocol}, HTTPHeader: headers,
		HTTPClient: a.client,
	})
	cancel()
	if err != nil {
		if res != nil {
			return fmt.Errorf("Grasp registration declined (HTTP %d)", res.StatusCode)
		}
		return errors.New("Grasp registration failed")
	}
	defer func() { _ = c.CloseNow() }()
	if c.Subprotocol() != protocol {
		return errors.New("Grasp link protocol not negotiated")
	}
	session, err := yamux.Server(websocket.NetConn(ctx, c, websocket.MessageBinary), config(), nil)
	if err != nil {
		return err
	}
	lifetime, stop := context.WithCancel(ctx)
	defer stop()
	closeSession := context.AfterFunc(ctx, func() { _ = session.Close() })
	defer closeSession()
	defer func() { _ = session.Close() }()
	go func() { <-session.CloseChan(); stop() }()
	serve(lifetime, session)
	return ErrOffline
}

// Use a dedicated trust store when an installation supplies a CA. Never pass
// registration credentials through an environment proxy or follow redirects.
func (a Agent) httpClient() (*http.Client, error) {
	cfg := &tls.Config{MinVersion: tls.VersionTLS12}
	if a.RootCA != "" {
		root, err := base64.StdEncoding.DecodeString(a.RootCA)
		cfg.RootCAs = x509.NewCertPool()
		if err != nil || !cfg.RootCAs.AppendCertsFromPEM(root) {
			return nil, errors.New("invalid Grasp link CA")
		}
	}
	return &http.Client{Transport: &http.Transport{TLSClientConfig: cfg}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, nil
}
