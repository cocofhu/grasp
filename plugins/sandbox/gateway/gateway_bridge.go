package gateway

import (
	"context"
	"net"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/cocofhu/grasp/link"
)

// Local listeners adapt existing HTTP/WS consumers without exposing the
// gateway key to a browser or teaching business code provider-specific URLs.
// They are process-local; stored ports must be refreshed on attach after boot.
type gatewayBridge struct {
	client    *GatewayClient
	ctx       context.Context
	cancel    context.CancelFunc
	mu        sync.Mutex
	closed    bool
	sequence  atomic.Uint64
	full      uint64
	latest    map[string]launchObservation
	listeners map[string]*gatewayListener
	wg        sync.WaitGroup
}

// Order comes from dispatch on this Server. Binding is opaque and a
// resumed snapshot may reuse both the binding and the original sockets.
type launchObservation struct {
	order   uint64
	binding string
	ctx     context.Context
	cancel  context.CancelFunc
}

type gatewayListener struct {
	listener net.Listener
	cancel   context.CancelFunc
	nativeID string
	binding  string
}

func newGatewayBridge(client *GatewayClient) *gatewayBridge {
	ctx, cancel := context.WithCancel(context.Background())
	return &gatewayBridge{client: client, ctx: ctx, cancel: cancel, listeners: map[string]*gatewayListener{}, latest: make(map[string]launchObservation)}
}

func (b *gatewayBridge) begin() uint64 {
	if b == nil {
		return 0
	}
	return b.sequence.Add(1)
}

// Commit observations only after the authenticated response has been
// validated. A late reader can reuse the same launch, never replace it.
func (b *gatewayBridge) observe(order uint64, id, binding string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	prev := b.latest[id]
	if order <= max(prev.order, b.full) {
		return prev.binding == binding
	}
	b.recordLaunch(order, id, binding)
	if prev.binding != binding {
		for key, ln := range b.listeners {
			if ln.nativeID == id && ln.binding != binding {
				b.drop(key, ln)
			}
		}
	}
	return true
}

// Keep the lifetime across repeated observations and Runner reconnects.
func (b *gatewayBridge) recordLaunch(order uint64, id, binding string) {
	prev := b.latest[id]
	if prev.binding != binding {
		if prev.cancel != nil {
			prev.cancel()
		}
		prev = launchObservation{binding: binding}
	}
	prev.order = order
	b.latest[id] = prev
}

// Only a complete, validated inventory can forget missing guests. The
// watermark also fences replies for IDs no longer retained in latest.
func (b *gatewayBridge) observeList(order uint64, rows map[string]string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if order <= b.full {
		return false
	}
	for id, prev := range b.latest {
		if prev.order > order && prev.binding != rows[id] {
			return false
		}
	}
	b.full = order
	for id, prev := range b.latest {
		if _, ok := rows[id]; !ok && prev.order <= order {
			if prev.cancel != nil {
				prev.cancel()
			}
			delete(b.latest, id)
		}
	}
	for id, binding := range rows {
		if b.latest[id].order <= order {
			b.recordLaunch(order, id, binding)
		}
	}
	for key, ln := range b.listeners {
		if b.latest[ln.nativeID].binding != ln.binding {
			b.drop(key, ln)
		}
	}
	return true
}

func (b *gatewayBridge) drop(key string, ln *gatewayListener) {
	ln.cancel()
	_ = ln.listener.Close()
	delete(b.listeners, key)
}

// A peer can delete a guest while nobody is viewing this Server's sandbox
// list. A disconnected link by itself never authorizes listener retirement.
func (b *gatewayBridge) reconcile() {
	defer b.wg.Done()
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		select {
		case <-b.ctx.Done():
			return
		case <-tick.C:
			b.mu.Lock()
			active := len(b.listeners) != 0
			b.mu.Unlock()
			if active {
				_, _ = b.client.poolInventory(b.ctx, inventoryPath)
			}
		}
	}
}

// Resolve and Application can consume a saved snapshot well after a
// newer Get. Check and allocate under the same lock as retirement.
func (b *gatewayBridge) listen(nativeID string, port int, binding string, t link.Target) (string, error) {
	return b.listenBound(b.ctx, nativeID, port, binding, binding, t)
}

func (b *gatewayBridge) listenBound(life context.Context, nativeID string, port int, launch, binding string, t link.Target) (string, error) {
	key := nativeID + "/" + binding + "/" + strconv.Itoa(int(t.Service)) + "/" + strconv.Itoa(port)
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return "", net.ErrClosed
	}
	if binding == "" || b.latest[nativeID].binding != launch || life.Err() != nil {
		return "", errObservationChanged
	}
	if existing := b.listeners[key]; existing != nil {
		return existing.listener.Addr().String(), nil
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithCancel(b.ctx)
	listener := &gatewayListener{listener: ln, cancel: cancel, nativeID: nativeID, binding: launch}
	b.listeners[key] = listener
	if binding != launch {
		// A private restore socket belongs to the database writer's lifetime.
		context.AfterFunc(life, func() {
			b.mu.Lock()
			defer b.mu.Unlock()
			if b.listeners[key] == listener {
				b.drop(key, listener)
			}
		})
	}
	b.wg.Add(1)
	go b.accept(ctx, ln, nativeID, binding, t)
	return ln.Addr().String(), nil
}

func (b *gatewayBridge) accept(ctx context.Context, ln net.Listener, nativeID, binding string, t link.Target) {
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
			stream, err := b.client.openService(ctx, nativeID, binding, t)
			if err != nil {
				return
			}
			defer func() { _ = stream.Close() }()
			link.Relay(ctx, stream, tcp)
		}()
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
