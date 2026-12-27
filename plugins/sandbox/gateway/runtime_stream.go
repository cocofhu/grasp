package gateway

import (
	"context"
	"net"
	"sync"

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
	if g.bridge == nil {
		return nil, link.ErrOffline
	}
	lifetime, err := g.bridge.acquireStream(native, binding)
	if err != nil {
		return nil, err
	}
	dial, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(lifetime, cancel)
	conn, err := g.openService(dial, native, binding, target)
	stop()
	cancel()
	if err != nil {
		g.bridge.wg.Done()
		return nil, err
	}
	closeStream := sync.OnceValue(func() error {
		defer g.bridge.wg.Done()
		return conn.Close()
	})
	if lifetime.Err() != nil {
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
