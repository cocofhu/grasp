package mcp

import (
	"encoding/json"
	"fmt"
	"maps"
	"strings"

	"github.com/rs/zerolog/log"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
)

const (
	jsonLiteralNull = "null"
)

// This file implements the session-scoped grasp-tool MCP over a minimal
// JSON-RPC dispatcher (transport-agnostic: a thin HTTP handler in the
// handlers package feeds request bodies in via ServeRPC). The in-container
// Cursor agent connects to it (URL + Bearer token injected at ACP
// session/new) and natively calls write_artifact / read_artifact /
// list_artifacts, so artifacts are produced through MCP rather than only
// harvested from the workspace.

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

// ServeRPC dispatches one session-scoped message. Notifications return HTTP 202.
func (h *Host) ServeRPC(sessionID, token string, body []byte) (status int, resp []byte) {
	var req rpcRequest
	if err := json.Unmarshal(body, &req); err != nil {
		log.Warn().Err(err).Str("session_id", sessionID).Msg("mcp rpc parse error")
		return 400, mustJSON(rpcResponse{JSONRPC: "2.0", Error: &rpcError{Code: -32700, Message: "parse error"}})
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
		return h.ok(req, map[string]any{"tools": h.listedTools(sessionID)})
	case rpcMethodToolsCall:
		return h.callTool(sessionID, token, req)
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

func (h *Host) callTool(sessionID, token string, req rpcRequest) (int, []byte) {
	var p toolsCallParams
	if err := json.Unmarshal(req.Params, &p); err != nil {
		log.Warn().Err(err).Str("session_id", sessionID).Msg("mcp tools/call params parse failed")
	}
	args := p.Arguments
	if args == nil {
		args = map[string]any{}
	}
	text, isErr := h.runTool(sessionID, token, p.Name, args)
	args = redactToolArgs(p.Name, args)
	loggedResult := text
	if !isErr && p.Name == string(toolNameReadArtifact) {
		loggedResult = fmt.Sprintf("[artifact body omitted: %d bytes]", len(text))
	} else if !isErr && p.Name == string(toolNameGetHistory) {
		loggedResult = fmt.Sprintf("[conversation body omitted: %d bytes]", len(text))
	} else if !isErr && p.Name == string(toolNameReadReference) {
		loggedResult = fmt.Sprintf("[reference body omitted: %d bytes]", len(text))
	}
	if isErr {
		log.Warn().Str("session_id", sessionID).Str("tool", p.Name).Str("result", trunc(lang.Default, text, 300)).Msg("mcp tool call failed")
	}
	h.mu.RLock()
	auditFn := h.auditHook
	h.mu.RUnlock()
	if auditFn != nil {
		auditFn(sessionID, p.Name, args, loggedResult, isErr)
	}
	return h.ok(req, toolResult(text, isErr))
}

// Keep private tasks, file contents and retired page-tool arguments out of
// audit callbacks, including for rejected calls.
func redactToolArgs(name string, args map[string]any) map[string]any {
	switch name {
	case string(models.WorkspaceToolHandoff), string(models.WorkspaceToolCreate):
		return nil
	case string(toolNameUploadImageArtifact), string(toolNameWriteArtifact):
		if content, ok := args["content"].(string); ok {
			out := maps.Clone(args)
			out["content"] = fmt.Sprintf("[file body omitted: %d bytes]", len(content))
			return out
		}
	default:
		if strings.HasPrefix(name, "page_") {
			return nil
		}
	}
	return args
}
