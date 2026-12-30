package codex

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"backend/internal/acp"
	"backend/internal/provider"
)

const platformPrefix = "grasp-tool_"

// Only opt in for the typed dynamicTools protocol and the unmodified
// managed MCP server. Native policy (e.g. disabled_tools) must still be
// enforced by Codex itself, so keep stdio for any additional settings.
func (s *session) supportsPlatform(ctx context.Context, init json.RawMessage) bool {
	var hello struct{ UserAgent string }
	var minor, patch int
	if len(s.opts.PlatformTools) == 0 || json.Unmarshal(init, &hello) != nil {
		return false
	}
	if n, _ := fmt.Sscanf(hello.UserAgent, "grasp/0.%d.%d", &minor, &patch); n != 2 || minor < 177 || minor == 177 && patch < 4 {
		return false
	}
	raw, err := s.conn.Call(ctx, "config/read", map[string]any{})
	var res struct {
		Config struct {
			Servers map[string]map[string]any `json:"mcp_servers"`
		}
	}
	if err != nil || json.Unmarshal(raw, &res) != nil {
		return false
	}
	entry := res.Config.Servers["grasp-tool"]
	args, _ := entry["args"].([]any)
	if entry["command"] != "grasp-runner" || len(args) != 2 || args[0] != "mcp" || args[1] != "--stdio" || entry["enabled"] != true || entry["tool_timeout_sec"] != nil {
		return false
	}
	for k := range entry {
		switch k {
		case "command", "args", "enabled", "environment_id", "tool_timeout_sec":
		default:
			return false
		}
	}
	return true
}

// Codex persists dynamic tools with the thread. Resume cannot add them to
// legacy threads or replace stale schemas. Remember only a fingerprint, and
// fall back to the managed MCP server when either part no longer matches.
func (s *session) platformStamp(thread string) string {
	raw, _ := json.Marshal(s.opts.PlatformTools)
	return fmt.Sprintf("%x", sha256.Sum256(append(raw, thread...)))
}

func (s *session) openPlatformThread(ctx context.Context, method string, params map[string]any, supported bool) error {
	path := filepath.Join(s.opts.StateDir, "codex-platform")
	if supported && method == "thread/resume" {
		supported = false
		if s.opts.StateDir != "" {
			data, err := os.ReadFile(path)
			supported = err == nil && string(data) == s.platformStamp(s.opts.ResumeSessionID)
		}
	}
	if supported {
		params["config"] = map[string]any{"mcp_servers.grasp-tool.enabled": false}
		if method == "thread/start" {
			var tools []map[string]any
			for _, tool := range s.opts.PlatformTools {
				tools = append(tools, map[string]any{"type": "function", "name": platformPrefix + tool.Name,
					"description": tool.Description, "inputSchema": tool.InputSchema})
			}
			params["dynamicTools"] = tools
		}
	}
	if err := s.openThread(ctx, method, params); err != nil {
		// An experimental API can reject the schema even on a supported
		// version. Retry only a definite parameter rejection at creation.
		const invalidParams = -32602
		var rpcErr *acp.RPCError
		if !supported || method != "thread/start" || !errors.As(err, &rpcErr) || rpcErr.Code != invalidParams {
			return err
		}
		delete(params, "config")
		delete(params, "dynamicTools")
		return s.openThread(ctx, method, params)
	}
	s.nativeTools = supported
	if supported && method == "thread/start" && s.opts.StateDir != "" {
		// Failure only costs reuse on the next process restart.
		_ = provider.WriteFileAtomic(path, []byte(s.platformStamp(s.threadID)))
	}
	return nil
}

type toolOutputItem struct {
	Type     string  `json:"type"`
	Text     *string `json:"text,omitempty"`
	ImageURL string  `json:"imageUrl,omitempty"`
}

type toolReply struct {
	Success bool             `json:"success"`
	Content []toolOutputItem `json:"contentItems"`
}

func (s *session) invokePlatform(raw json.RawMessage) toolReply {
	unavailable := toolReply{Content: []toolOutputItem{{Type: "inputText", Text: new("tool unavailable")}}}
	var req struct {
		Params struct {
			turnRef
			Namespace, Tool, CallID string
			Arguments               json.RawMessage
		}
	}
	if json.Unmarshal(raw, &req) != nil {
		return unavailable
	}
	p := req.Params
	name, ok := strings.CutPrefix(p.Tool, platformPrefix)
	if !ok || name == "" || p.Namespace != "" || p.CallID == "" || p.TurnID == "" || p.ThreadID == "" {
		return unavailable
	}
	// The reader dispatches requests asynchronously. Capture this particular
	// prompt before waiting for its turn/start receipt, then check both ids.
	s.mu.Lock()
	t := s.turn
	if t == nil || t.platform == nil || p.ThreadID != s.threadID {
		s.mu.Unlock()
		return unavailable
	}
	ready := t.bound
	s.mu.Unlock()
	<-ready
	s.mu.Lock()
	call := t.platform
	valid := s.turn == t && t.id == p.TurnID && call != nil
	s.mu.Unlock()
	if !valid {
		return unavailable
	}
	var result struct {
		IsError bool
		Content []struct{ Type, Text, Data, MimeType string }
	}
	if json.Unmarshal(call(name, p.Arguments), &result) != nil {
		return unavailable
	}
	s.mu.Lock()
	valid = s.turn == t && t.platform != nil
	s.mu.Unlock()
	if !valid {
		return unavailable
	}
	reply := toolReply{Success: !result.IsError, Content: []toolOutputItem{}}
	for _, c := range result.Content {
		switch c.Type {
		case "text":
			reply.Content = append(reply.Content, toolOutputItem{Type: "inputText", Text: &c.Text})
		case "image":
			reply.Content = append(reply.Content, toolOutputItem{Type: "inputImage", ImageURL: "data:" + c.MimeType + ";base64," + c.Data})
		}
	}
	return reply
}

// Preserve MCP titles, dispatch markers, text and external-action receipts
// in the existing event path even when Codex used a dynamic function.
func (item *threadItem) normalizePlatformCall() {
	item.Type, item.Server = "mcpToolCall", "grasp-tool"
	item.Tool = strings.TrimPrefix(item.Tool, platformPrefix)
	if item.Success == nil {
		return
	}
	var content []map[string]string
	for _, c := range item.ContentItems {
		if c.Type == "inputText" && c.Text != nil {
			content = append(content, map[string]string{"type": "text", "text": *c.Text})
		}
	}
	if !*item.Success {
		item.Status = "failed"
	}
	item.Result, _ = json.Marshal(map[string]any{"content": content, "isError": !*item.Success})
}
