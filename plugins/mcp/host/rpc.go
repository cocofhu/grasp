package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/rs/zerolog/log"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	grantsapi "github.com/cocofhu/grasp/plugins/agent/api/grants"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
)

const (
	jsonLiteralNull = "null"
)

const mcpProtocolVersion = "2024-11-05"

// AuthorizeSession reports whether token is the one bound to sessionID. Exported for
// the HTTP transport layer.
func (h *Host) AuthorizeSession(sessionID, token string) bool { return h.authorize(sessionID, token) }

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  rpcMethod       `json:"method"`
	Params  json.RawMessage `json:"params"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// ServeRPC dispatches one in-process message without an HTTP request.
func (h *Host) ServeRPC(sessionID, token string, body []byte) (status int, resp []byte) {
	release := h.acquireToolScope(sessionID)
	if release == nil {
		return 401, nil
	}
	defer release()
	return h.serveRPC(context.Background(), sessionID, token, body)
}

func (h *Host) serveRPC(ctx context.Context, sessionID, token string, body []byte) (int, []byte) {
	if h.catalog() == nil {
		return 503, mustJSON(rpcResponse{JSONRPC: "2.0", Error: &rpcError{Code: -32002, Message: "tools not ready"}})
	}
	// A bearer belongs only in the authorization header. Reject a reflected
	// credential before parsing client IDs, parameters or audit fields.
	if token != "" && bytes.Contains(body, []byte(token)) {
		return 400, nil
	}
	var req rpcRequest
	if err := json.Unmarshal(body, &req); err != nil {
		log.Warn().Err(err).Str("session_ref", apperr.DiagnosticRef(sessionID)).Msg("mcp rpc parse error")
		return 400, mustJSON(rpcResponse{JSONRPC: "2.0", Error: &rpcError{Code: -32700, Message: "parse error"}})
	}
	// Handshakes and session management terminate at the local stdio process.
	if isRunner(ctx) && req.Method != rpcMethodToolsCall && req.Method != rpcMethodToolsList {
		return 400, nil
	}
	_, binary := ctx.Value(uploadKey{}).(upload)
	if (binary || ctx.Value(downloadKey{}) != nil) && (req.Method != rpcMethodToolsCall || len(req.ID) == 0 || string(req.ID) == jsonLiteralNull) {
		return 400, nil
	}
	// Notifications (no id) get no JSON-RPC response.
	isNotification := len(req.ID) == 0 || string(req.ID) == jsonLiteralNull

	switch req.Method {
	case rpcMethodInitialize:
		// Echo the client's protocol version when present (compat across
		// MCP revisions); fall back to our supported version.
		ver := mcpProtocolVersion
		var ip struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		if json.Unmarshal(req.Params, &ip) == nil && ip.ProtocolVersion != "" {
			ver = ip.ProtocolVersion
		}
		return h.ok(req, map[string]any{
			"protocolVersion": ver,
			"capabilities":    map[string]any{"tools": map[string]any{"listChanged": true}},
			"serverInfo":      map[string]any{"name": "grasp-tool", "version": "1.0.0"},
		})
	case rpcMethodNotificationsInitialized, rpcMethodNotificationsCancelled:
		return 202, nil
	case rpcMethodPing:
		return h.ok(req, map[string]any{})
	case rpcMethodToolsList:
		p, reason := h.access(ctx, sessionID, token, true)
		if reason != "" {
			return 401, nil
		}
		return h.ok(req, map[string]any{"tools": h.listFor(p.caps)})
	case rpcMethodToolsCall:
		return h.callTool(ctx, sessionID, token, req)
	default:
		if isNotification {
			return 202, nil
		}
		return h.err(req, -32601, "method not found: "+string(req.Method))
	}
}

func (h *Host) ok(req rpcRequest, result any) (int, []byte) {
	return 200, mustJSON(rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: result})
}

func (h *Host) err(req rpcRequest, code int, msg string) (int, []byte) {
	return 200, mustJSON(rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: code, Message: msg}})
}

// toolResult builds an MCP tools/call result with a single text block.
func toolResult(text string, isErr bool) map[string]any {
	return map[string]any{
		"content": []map[string]any{{"type": "text", "text": text}},
		"isError": isErr,
	}
}

type toolsCallParams struct {
	Name      string         `json:"name"`
	Arguments map[string]any `json:"arguments"`
}

func (h *Host) callTool(ctx context.Context, sessionID, token string, req rpcRequest) (int, []byte) {
	var p toolsCallParams
	// A revision can exceed the exact range of float64. Preserve numeric
	// literals until the provider has checked the type and range.
	decoder := json.NewDecoder(bytes.NewReader(req.Params))
	decoder.UseNumber()
	if err := decoder.Decode(&p); err != nil {
		log.Warn().Err(err).Str("session_ref", apperr.DiagnosticRef(sessionID)).Msg("mcp tools/call params parse failed")
		return h.err(req, -32602, "invalid tool parameters")
	}
	args := p.Arguments
	if args == nil {
		args = map[string]any{}
	}
	text, isErr := h.runTool(ctx, sessionID, token, p.Name, args)
	if token != "" && strings.Contains(text, token) {
		text, isErr = ErrUnauthorized.Error(), true
	}
	loggedResult := text
	if entry, ok := h.tools.Lookup(toolapi.ToolName(p.Name)); ok {
		args = redactToolArgs(p.Name, args)
		if !isErr && entry.OmitBody != "" {
			loggedResult = fmt.Sprintf("[%s body omitted: %d bytes]", entry.OmitBody, len(text))
		}
	} else {
		// No registered provider defines what is safe to log for an unknown tool.
		args = nil
	}
	if isErr {
		log.Warn().Str("session_ref", apperr.DiagnosticRef(sessionID)).Int("result_bytes", len(text)).Msg("mcp tool call failed")
	}
	h.mu.RLock()
	auditFn := h.auditHook
	h.mu.RUnlock()
	if auditFn != nil {
		auditFn(sessionID, p.Name, args, loggedResult, isErr)
	}
	return h.ok(req, toolResult(text, isErr))
}

// Keep private tasks and file contents out of audit callbacks, including for rejected calls.
func redactToolArgs(name string, args map[string]any) map[string]any {
	switch name {
	case grantsapi.ToolCreateSession, grantsapi.ToolListSessions, grantsapi.ToolSendMessage, grantsapi.ToolGetMessages:
		return nil
	case string(toolNameGetArtifact):
		return map[string]any{"artifact_id": whitelistArg(args, "artifact_id"), "ref": whitelistArg(args, "ref")}
	case string(toolNameRegisterArtifact), string(toolNameSendArtifact):
		return map[string]any{"name": whitelistArg(args, "name")}
	default:
		return args
	}
}
