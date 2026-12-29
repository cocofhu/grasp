package gateway

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"sync"
	"time"

	"github.com/cocofhu/grasp/link"
)

// acquireStream registers the open before releasing the observation lock.
// Retirement also cancels a pending upgrade. Close waits for both kinds.
func (b *gatewayBridge) acquireStream(native, binding string) (context.Context, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return nil, net.ErrClosed
	}
	launch := b.latest[native]
	if binding == "" || launch.binding != binding {
		return nil, errObservationChanged
	}
	if launch.ctx == nil {
		launch.ctx, launch.cancel = context.WithCancel(b.ctx)
		b.latest[native] = launch
	}
	b.wg.Add(1)
	return launch.ctx, nil
}

// OpenStream opens a named service on this pool. The caller's context bounds
// acquisition only. The caller, launch retirement or pool shutdown can close it.
func (g *GatewayClient) OpenStream(ctx context.Context, native, binding string, target link.Target) (net.Conn, error) {
	return g.openStream(ctx, native, binding, target, nil)
}

// Even a private SSH stream belongs to the observed launch. A claim only
// substitutes its transport credential and adds an earlier expiry.
func (g *GatewayClient) openStream(ctx context.Context, native, binding string, target link.Target, writer *workspaceWriter) (net.Conn, error) {
	if g.bridge == nil {
		return nil, link.ErrOffline
	}
	lifetime, err := g.bridge.acquireStream(native, binding)
	if err != nil {
		return nil, err
	}
	release := func() { g.bridge.wg.Done() }
	if writer != nil {
		if target.Service != link.SSH || writer.token == "" || writer.life.Err() != nil {
			release()
			return nil, link.ErrOffline
		}
		binding = writer.token
		private, revoke := context.WithCancel(lifetime)
		stopWriter := context.AfterFunc(writer.life, revoke)
		release = func() {
			stopWriter()
			revoke()
			g.bridge.wg.Done()
		}
		lifetime = private
	}
	dial, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(lifetime, cancel)
	conn, err := g.openService(dial, native, binding, target)
	stop()
	cancel()
	if err != nil {
		release()
		return nil, err
	}
	closeStream := sync.OnceValue(func() error {
		defer release()
		return conn.Close()
	})
	if lifetime.Err() != nil || (writer != nil && writer.life.Err() != nil) {
		_ = closeStream()
		return nil, errObservationChanged
	}
	return &runtimeStream{Conn: conn, closeStream: closeStream,
		stop: context.AfterFunc(lifetime, func() { _ = closeStream() })}, nil
}

type runtimeStream struct {
	net.Conn
	closeStream func() error
	stop        func() bool
}

func (s *runtimeStream) Close() error {
	s.stop()
	return s.closeStream()
}

// OpenMetrics never acquires or resumes a stopped sandbox.
func (m *Manager) OpenMetrics(ctx context.Context, name string) (net.Conn, error) {
	sb, err := m.Attach(ctx, name)
	if err != nil {
		return nil, err
	}
	return m.gw.openRuntime(ctx, sb.ID, sb.runtimeBinding, link.Target{Service: link.Metrics})
}

func (m *Manager) ManagedService(ctx context.Context, name string, q link.ManagedRequest) (link.ManagedResult, error) {
	var result link.ManagedResult
	sb, err := m.Attach(ctx, name)
	if err != nil {
		return result, err
	}
	c, err := m.gw.openRuntime(ctx, sb.ID, sb.runtimeBinding, link.Target{Service: link.Managed})
	if err != nil {
		return result, err
	}
	defer func() { _ = c.Close() }()
	stop := context.AfterFunc(ctx, func() { _ = c.Close() })
	defer stop()
	_ = c.SetDeadline(time.Now().Add(12 * time.Second))
	if err = json.NewEncoder(c).Encode(q); err != nil {
		return result, err
	}
	err = json.NewDecoder(io.LimitReader(c, 512<<10)).Decode(&result)
	return result, err
}
