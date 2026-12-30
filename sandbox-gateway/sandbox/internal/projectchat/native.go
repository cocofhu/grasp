package projectchat

import (
	"context"
	"encoding/json"
	"net"
	"strconv"
	"sync"
	"sync/atomic"

	"backend/internal/provider"
)

// nativeCalls multiplexes MCP on the Worker's private, single-prompt control
// socket. Closing it revokes the grant. An old callback cannot find a new
// socket, even if the provider process outlives both prompts.
func nativeCalls(ctx context.Context, c net.Conn) (provider.PlatformCall, <-chan struct{}) {
	var seq atomic.Uint64
	var writes sync.Mutex
	var pending sync.Map
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer func() { _ = c.Close() }()
		dec := json.NewDecoder(c)
		for {
			var reply struct {
				ID     uint64
				Result json.RawMessage
			}
			if dec.Decode(&reply) != nil {
				return
			}
			if ch, ok := pending.LoadAndDelete(reply.ID); ok {
				ch.(chan json.RawMessage) <- reply.Result
			}
		}
	}()
	enc := json.NewEncoder(c)
	return func(name string, args json.RawMessage) json.RawMessage {
		if ctx.Err() != nil {
			return nil
		}
		params, err := json.Marshal(struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}{name, args})
		if err != nil || len(params) > maxBody {
			return nil
		}
		id := seq.Add(1)
		ch := make(chan json.RawMessage, 1)
		pending.Store(id, ch)
		defer pending.Delete(id)
		writes.Lock()
		err = enc.Encode(mcpRequest{JSONRPC: "2.0", ID: json.RawMessage(strconv.FormatUint(id, 10)), Method: "tools/call", Params: params})
		writes.Unlock()
		if err != nil {
			return nil
		}
		select {
		case result := <-ch:
			if ctx.Err() == nil {
				return result
			}
		case <-ctx.Done():
		case <-done:
		}
		return nil
	}, done
}
