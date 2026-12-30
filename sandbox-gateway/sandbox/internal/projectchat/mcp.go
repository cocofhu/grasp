package projectchat

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

type toolCatalog struct {
	uploads  sync.Map
	cache    *artifactCache
	root     *os.Root
	cwd      string
	maxBytes int64
	schemas  json.RawMessage
	names    map[string]bool
}

func parseCatalog(data json.RawMessage) (*toolCatalog, error) {
	var schemas []json.RawMessage
	if json.Unmarshal(data, &schemas) != nil || len(schemas) == 0 {
		return nil, errConfig
	}
	tools := &toolCatalog{schemas: data, names: make(map[string]bool, len(schemas))}
	for _, schema := range schemas {
		var tool struct {
			Name     string
			MaxBytes int64 `json:"x-grasp-max-bytes"`
		}
		if json.Unmarshal(schema, &tool) != nil || tool.Name == "" || tools.names[tool.Name] {
			return nil, errConfig
		}
		if tool.Name == registerArtifact || tool.Name == sendArtifact {
			if tool.MaxBytes <= 0 || tools.maxBytes != 0 && tools.maxBytes != tool.MaxBytes {
				return nil, errConfig
			}
			tools.maxBytes = tool.MaxBytes
		}
		tools.names[tool.Name] = true
	}
	return tools, nil
}

type mcpRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type mcpResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   any             `json:"error,omitempty"`
}

// The native CLI can discover schemas before the first prompt is admitted.
// Only the Server can authorize an invocation or refresh a live listing.
func (tools *toolCatalog) local(req mcpRequest) any {
	switch req.Method {
	case "initialize":
		var init struct{ ProtocolVersion string }
		if json.Unmarshal(req.Params, &init) != nil || init.ProtocolVersion == "" {
			init.ProtocolVersion = "2024-11-05"
		}
		return map[string]any{
			"protocolVersion": init.ProtocolVersion,
			"capabilities":    map[string]any{"tools": struct{}{}},
			"serverInfo":      map[string]string{"name": "grasp-tool", "version": "1.0.0"},
		}
	case "ping":
		return struct{}{}
	case "tools/list":
		return map[string]any{"tools": tools.schemas}
	}
	return nil
}

// No proxy environment, redirects, cookies, caller headers or retries. The
// endpoint and bearer come exclusively from the private start envelope.
var platformTransport = &http.Transport{DisableKeepAlives: true, ExpectContinueTimeout: 5 * time.Minute}

func (turn *platformTurn) invoke(ctx context.Context, req mcpRequest) any {
	if turn == nil || turn.ctx.Err() != nil {
		return nil
	}
	requestCtx, cancel := context.WithCancel(turn.ctx)
	defer cancel()
	stop := context.AfterFunc(ctx, cancel)
	defer stop()
	data, err := json.Marshal(req)
	if err != nil {
		return nil
	}
	post, err := http.NewRequestWithContext(requestCtx, http.MethodPost, turn.access.endpoint, bytes.NewReader(data))
	if err != nil {
		return nil
	}
	post.Header.Set("Content-Type", "application/json")
	result := turn.roundTrip(post, req.ID)
	if result == nil {
		return nil
	}
	return result
}

func (turn *platformTurn) roundTrip(post *http.Request, id json.RawMessage) json.RawMessage {
	post.Header.Set("Authorization", turn.access.authorization)
	resp, err := platformTransport.RoundTrip(post)
	if err != nil {
		return nil
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	token := strings.TrimPrefix(turn.access.authorization, "Bearer ")
	if err != nil || len(body) > maxBody || bytes.Contains(body, []byte(token)) || turn.ctx.Err() != nil {
		return nil
	}
	var out struct {
		JSONRPC    string
		ID, Result json.RawMessage
	}
	if json.Unmarshal(body, &out) != nil || out.JSONRPC != "2.0" || !bytes.Equal(out.ID, id) || len(out.Result) == 0 {
		return nil
	}
	return out.Result
}

func (tools *toolCatalog) dispatch(ctx context.Context, turn *platformTurn, req mcpRequest) any {
	switch req.Method {
	case "tools/call":
		var call struct {
			Name      string
			Arguments map[string]json.RawMessage
		}
		if json.Unmarshal(req.Params, &call) != nil || !tools.names[call.Name] {
			return nil
		}
		if call.Name == getArtifact {
			return tools.get(ctx, turn, req)
		}
		if _, path := call.Arguments["path"]; call.Name == registerArtifact || call.Name == sendArtifact && path {
			return tools.upload(ctx, turn, req, call.Name, call.Arguments)
		}
		return turn.invoke(ctx, req)
	case "tools/list":
		if turn != nil {
			return turn.invoke(ctx, req)
		}
	}
	return tools.local(req)
}

// Read the start of each stdio line before pinning. Even a partial line or
// a slow Server must never cause a lookup against the next operation.
func serveMCP(ctx context.Context, rw io.ReadWriter, tools *toolCatalog, pin func() *platformTurn) {
	serveMCPStream(ctx, rw, tools, pin, func() {})
}

func serveMCPStream(ctx context.Context, rw io.ReadWriter, tools *toolCatalog, pin func() *platformTurn, onEOF func()) {
	reader := bufio.NewReader(rw)
	out := json.NewEncoder(rw)
	var writes sync.Mutex
	var calls sync.WaitGroup
	defer calls.Wait()
	defer onEOF()
	pending := make(chan struct{}, 16)
	for {
		if _, err := reader.Peek(1); err != nil {
			return
		}
		turn := pin()
		var line []byte
		for {
			chunk, more, err := reader.ReadLine()
			if err != nil || len(line)+len(chunk) > maxBody {
				return
			}
			line = append(line, chunk...)
			if !more {
				break
			}
		}
		var req mcpRequest
		if json.Unmarshal(line, &req) != nil || req.JSONRPC != "2.0" || len(req.ID) == 0 || string(req.ID) == "null" {
			continue
		}
		if turn != nil && bytes.Contains(line, []byte(strings.TrimPrefix(turn.access.authorization, "Bearer "))) {
			return
		}
		select {
		case pending <- struct{}{}:
		default:
			return
		}
		calls.Go(func() {
			defer func() { <-pending }()
			result := tools.dispatch(ctx, turn, req)
			writes.Lock()
			defer writes.Unlock()
			_ = out.Encode(req.response(turn, result))
		})
	}
}

func (req mcpRequest) response(turn *platformTurn, result any) mcpResponse {
	resp := mcpResponse{JSONRPC: "2.0", ID: req.ID}
	switch {
	case result == nil && req.Method != "tools/call" && req.Method != "tools/list":
		// Clients may probe optional methods before initialize.
		resp.Error = map[string]any{"code": -32601, "message": "method not found"}
	case result == nil || turn != nil && turn.ctx.Err() != nil:
		resp.Error = map[string]any{"code": -32001, "message": "tool unavailable"}
	default:
		resp.Result = result
	}
	return resp
}
