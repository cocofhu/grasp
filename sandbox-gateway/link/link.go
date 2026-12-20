// Package link connects a resource pool or a project runtime to Grasp.
// Only the Grasp side opens streams. An agent never binds an IP socket.
package link

import (
	"context"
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
	RunnerPath     = "/_grasp/runner"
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
	cfg.KeepAliveInterval = 15 * time.Second
	cfg.LogOutput = io.Discard
	return cfg
}

// Agent supplies a single identity to all configured Server replicas.
// The caller must not allow sandbox input to select a Server.
type Agent struct {
	Pool     string
	Instance string
	Key      string
}

// Endpoint only permits unencrypted links for loopback development.
func (a Agent) Endpoint(origin string) (string, error) {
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
	if strings.TrimSpace(a.Key) == "" || strings.TrimSpace(a.Pool) == "" || strings.ContainsAny(a.Pool+a.Instance+a.Key, "\r\n\t ") {
		return "", errors.New("invalid Grasp link identity")
	}
	u.Path = RunnerPath
	if a.Instance != "" {
		u.Path = RuntimePath
	}
	return u.String(), nil
}

// Run serves a separate outbound connection to each replica. Disconnected
// replicas back off independently. No request or stream is replayed here.
func (a Agent) Run(ctx context.Context, origins []string, serve func(context.Context, net.Listener), report func(error)) error {
	if len(origins) == 0 {
		return errors.New("no Grasp Server configured")
	}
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
	if a.Instance != "" {
		headers.Set(InstanceHeader, a.Instance)
	}
	headers.Set("Authorization", "Bearer "+a.Key)
	dialCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	c, res, err := websocket.Dial(dialCtx, endpoint, &websocket.DialOptions{
		Subprotocols: []string{protocol}, HTTPHeader: headers,
		HTTPClient: &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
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
