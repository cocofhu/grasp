// Package link connects a sandbox Runner to its pool Gateway.
// Only the Gateway opens streams. A Runner never binds an IP socket.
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
	"strconv"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/libp2p/go-yamux/v5"
)

const (
	RegistrationPath = "/runner"
	GenerationHeader = "Grasp-Generation"
	PoolHeader       = "Grasp-Pool"
	InstanceHeader   = "Grasp-Instance"
	protocol         = "grasp-stream-v2"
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

// Agent holds the identity for one launch in one pool.
type Agent struct {
	// RootCA is an optional base64-encoded PEM trust bundle for private installations.
	RootCA     string
	client     *http.Client
	Pool       string
	Instance   string
	Generation string
	Key        string
}

// ValidateGateway requires one fixed WSS path without credentials or redirects.
func ValidateGateway(endpoint string) error {
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "wss" || u.Hostname() == "" || u.User != nil ||
		endpoint != "wss://"+u.Host+RegistrationPath || strings.ContainsAny(u.Host, ",*%") || strings.HasSuffix(u.Host, ":") {
		return errors.New("expected wss://<pool-gateway>/runner")
	}
	if u.Port() != "" {
		if port, err := strconv.ParseUint(u.Port(), 10, 16); err != nil || port == 0 {
			return errors.New("invalid Gateway port")
		}
	}
	return nil
}

// Run maintains a single outbound registration. A disconnect never replays work.
func (a Agent) Run(ctx context.Context, endpoint string, serve func(context.Context, net.Listener), report func(error)) error {
	if a.Binding() == "" || strings.ContainsAny(a.Pool+a.Instance+a.Key+a.Generation, "\r\n\t ") {
		return errors.New("invalid Runner identity")
	}
	if err := ValidateGateway(endpoint); err != nil {
		return err
	}
	client, err := a.httpClient()
	if err != nil {
		return err
	}
	a.client = client
	delay := 250 * time.Millisecond
	for ctx.Err() == nil {
		start := time.Now()
		err := a.connect(ctx, endpoint, serve)
		if ctx.Err() != nil {
			break
		}
		if report != nil {
			report(err)
		}
		if time.Since(start) > time.Minute {
			delay = 250 * time.Millisecond
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(delay/2 + rand.N(delay/2)):
		}
		delay = min(delay*2, 15*time.Second)
	}
	return ctx.Err()
}

func (a Agent) connect(ctx context.Context, endpoint string, serve func(context.Context, net.Listener)) error {
	headers := http.Header{}
	headers.Set(PoolHeader, a.Pool)
	headers.Set(InstanceHeader, a.Instance)
	headers.Set(GenerationHeader, a.Generation)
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
