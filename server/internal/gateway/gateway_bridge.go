package gateway

import (
	"context"
	"net"
	"strconv"
	"sync"

	"github.com/cocofhu/grasp/link"
)

// Local listeners adapt existing HTTP/WS/SSH consumers without exposing the
// gateway key to a browser or teaching business code provider-specific URLs.
// They are process-local; stored ports must be refreshed on attach after boot.
type gatewayBridge struct {
	client    *GatewayClient
	ctx       context.Context
	cancel    context.CancelFunc
	mu        sync.Mutex
	closed    bool
	listeners map[string]*gatewayListener
	wg        sync.WaitGroup
}

type gatewayListener struct {
	listener net.Listener
	cancel   context.CancelFunc
	nativeID string
	binding  string
}

func newGatewayBridge(client *GatewayClient) *gatewayBridge {
	ctx, cancel := context.WithCancel(context.Background())
	return &gatewayBridge{client: client, ctx: ctx, cancel: cancel, listeners: map[string]*gatewayListener{}}
}

// A sibling controller can release and recreate the same native ID. Keep
// the current binding's listeners across reconnects, and retire only offline
// predecessors when we see the new Runtime.
func (b *gatewayBridge) retireOffline(nativeID, binding string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.client.guests.Connected(binding) {
		return
	}
	for key, ln := range b.listeners {
		if ln.nativeID == nativeID && ln.binding != binding && !b.client.guests.Connected(ln.binding) {
			ln.cancel()
			_ = ln.listener.Close()
			delete(b.listeners, key)
		}
	}
}

func (b *gatewayBridge) listen(nativeID string, port int, binding string, t link.Target) (string, error) {
	key := nativeID + "/" + binding + "/" + strconv.Itoa(int(t.Service)) + "/" + strconv.Itoa(port)
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return "", net.ErrClosed
	}
	if existing := b.listeners[key]; existing != nil {
		return existing.listener.Addr().String(), nil
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithCancel(b.ctx)
	b.listeners[key] = &gatewayListener{listener: ln, cancel: cancel, nativeID: nativeID, binding: binding}
	b.wg.Add(1)
	go b.accept(ctx, ln, binding, t)
	return ln.Addr().String(), nil
}

func (b *gatewayBridge) accept(ctx context.Context, ln net.Listener, binding string, t link.Target) {
	defer b.wg.Done()
	for {
		tcp, err := ln.Accept()
		if err != nil {
			return
		}
		b.mu.Lock()
		if b.closed || ctx.Err() != nil {
			b.mu.Unlock()
			_ = tcp.Close()
			return
		}
		b.wg.Add(1)
		b.mu.Unlock()
		go func() {
			defer b.wg.Done()
			defer func() { _ = tcp.Close() }()
			stream, err := b.client.guests.Request(ctx, binding, t)
			if err != nil {
				return
			}
			defer func() { _ = stream.Close() }()
			link.Relay(ctx, stream, tcp)
		}()
	}
}

func (b *gatewayBridge) remove(nativeID string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for key, ln := range b.listeners {
		if ln.nativeID == nativeID {
			if ln.binding != "" {
				b.client.guests.Disconnect(ln.binding)
			}
			ln.cancel()
			_ = ln.listener.Close()
			delete(b.listeners, key)
		}
	}
}

func (b *gatewayBridge) close() {
	b.mu.Lock()
	b.closed = true
	b.cancel()
	for _, ln := range b.listeners {
		ln.cancel()
		_ = ln.listener.Close()
	}
	b.listeners = map[string]*gatewayListener{}
	b.mu.Unlock()
	b.wg.Wait()
}
