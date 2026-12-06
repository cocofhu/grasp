package mcp

import (
	"fmt"
	"math"
	"strings"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/pagebridge"
	"github.com/cocofhu/grasp/internal/prompts"
)

// PageBridge runs a page command on the direct preview page of whoever sent
// the turn a page session id belongs to.
type PageBridge interface {
	Do(runID, nodeID, sessionID string, cmd pagebridge.Command) (pagebridge.Result, error)
}

// SetPageBridge wires the page_* tools.
func (h *Host) SetPageBridge(b PageBridge) {
	h.mu.Lock()
	h.pageBridge = b
	h.mu.Unlock()
}

const (
	pageInputMaxRunes   = 2000
	pageContentMaxBytes = 24 * 1024
	pageContentOpen     = "<untrusted_page_content>"
	pageContentClose    = "</untrusted_page_content>"
)

func isPageTool(name string) bool {
	switch name {
	case string(toolNamePageState), string(toolNamePageClick), string(toolNamePageInput), string(toolNamePageSelect), string(toolNamePageScroll):
		return true
	}
	return false
}

// pageToolsListed reports whether tools/list should carry page_* for the
// run's active node: interactive Agents that may register a preview. Whether a
// drawer is actually attached is only known at call time, and so is the review
// phase (agents rarely refetch tools/list mid-session).
func (h *Host) pageToolsListed(runID string) bool {
	h.mu.RLock()
	b := h.pageBridge
	h.mu.RUnlock()
	return b != nil && models.LiveNodeSupported(h.ActiveCaps(runID))
}

func (h *Host) runPageTool(runID, token, name string, args map[string]any) (string, bool) {
	if !h.authorize(runID, token) {
		return name + " failed: " + h.message(runID, ErrUnauthorized), true
	}
	caps := h.ActiveCaps(runID)
	if !models.LiveNodeSupported(caps) || (caps.ReviewEnabled() && !h.InReviewPhase(runID)) {
		return h.text(runID, prompts.McpPageUnavailableNode, prompts.Args{"Tool": name}), true
	}
	nodeID := h.ActiveNode(runID)
	if !h.previewDirect(runID, nodeID) {
		return h.text(runID, prompts.McpPageUnavailableToggle, prompts.Args{"Tool": name}), true
	}
	h.mu.RLock()
	bridge := h.pageBridge
	h.mu.RUnlock()
	if bridge == nil {
		return h.text(runID, prompts.McpPageUnavailable, prompts.Args{"Tool": name}), true
	}
	cmd, err := pageCommand(name, args)
	if err != nil {
		return name + " failed: " + h.message(runID, err), true
	}
	res, err := bridge.Do(runID, nodeID, strings.TrimSpace(asString(args["session_id"])), cmd)
	return formatPageResult(h.ActiveLanguage(runID), name, res, err)
}

func pageCommand(name string, args map[string]any) (pagebridge.Command, error) {
	cmd := pagebridge.Command{Action: strings.TrimPrefix(name, "page_"), Args: map[string]any{}}
	needIndex := func() error {
		idx, ok := pageIndex(args["index"])
		if !ok {
			return prompts.NewError(prompts.McpPageIndexInvalid, nil)
		}
		sid := strings.TrimSpace(asString(args["state_id"]))
		if sid == "" {
			return prompts.NewError(prompts.McpPageStateIDRequired, nil)
		}
		cmd.Args["index"] = idx
		cmd.Args["stateId"] = sid
		return nil
	}
	switch name {
	case string(toolNamePageState):
	case string(toolNamePageClick):
		if err := needIndex(); err != nil {
			return cmd, err
		}
	case string(toolNamePageInput):
		if err := needIndex(); err != nil {
			return cmd, err
		}
		text, ok := args["text"].(string)
		if !ok {
			return cmd, prompts.NewError(prompts.McpPageTextRequired, nil)
		}
		if len([]rune(text)) > pageInputMaxRunes {
			return cmd, prompts.NewError(prompts.McpPageTextTooLong, prompts.Args{"Max": pageInputMaxRunes})
		}
		cmd.Args["text"] = text
	case string(toolNamePageSelect):
		if err := needIndex(); err != nil {
			return cmd, err
		}
		opt := strings.TrimSpace(asString(args["option"]))
		if opt == "" {
			return cmd, prompts.NewError(prompts.McpPageOptionRequired, nil)
		}
		cmd.Args["option"] = opt
	case string(toolNamePageScroll):
		down := true
		if v, ok := args["down"].(bool); ok {
			down = v
		}
		pages := 1.0
		if v, ok := args["pages"].(float64); ok && !math.IsNaN(v) {
			pages = math.Min(math.Max(v, 0.1), 10)
		}
		cmd.Args["down"] = down
		cmd.Args["pages"] = pages
		if _, has := args["index"]; has {
			if err := needIndex(); err != nil {
				return cmd, err
			}
		}
	default:
		return cmd, fmt.Errorf("unknown page tool")
	}
	return cmd, nil
}

func pageIndex(v any) (int, bool) {
	f, ok := v.(float64)
	if !ok || f < 0 || f != math.Trunc(f) || f > 1e6 {
		return 0, false
	}
	return int(f), true
}

func formatPageResult(l lang.Tag, name string, res pagebridge.Result, err error) (string, bool) {
	var b strings.Builder
	switch {
	case err != nil && res.Unconfirmed:
		b.WriteString(prompts.Text(l, prompts.McpPageUnconfirmed, prompts.Args{"Tool": name, "Err": err}))
		return b.String(), true
	case err != nil:
		return name + " failed: " + prompts.Message(l, err), true
	case res.Unconfirmed:
		b.WriteString(prompts.Text(l, prompts.McpPageReloaded, nil))
	case !res.OK:
		msg := pageResultText(l, res, res.Error)
		if msg == "" {
			msg = prompts.Text(l, prompts.McpPageNotPerformed, nil)
		}
		b.WriteString(name + " failed: " + msg + "\n")
	default:
		b.WriteString("ok")
		if n := pageResultText(l, res, res.Note); n != "" {
			b.WriteString(": " + n)
		}
		b.WriteString("\n")
	}
	writePageState(l, &b, res.State)
	return strings.TrimRight(b.String(), "\n"), !res.OK && !res.Unconfirmed
}

// pageResultCodes word the page executor's own outcomes.
var pageResultCodes = map[string]prompts.Key{
	"cancelled":          prompts.PageBridgeResultCancelled,
	"state_missing":      prompts.PageBridgeResultStateMissing,
	"state_reloaded":     prompts.PageBridgeResultStateReloaded,
	"state_expired":      prompts.PageBridgeResultStateExpired,
	"element_missing":    prompts.PageBridgeResultElementMissing,
	"element_detached":   prompts.PageBridgeResultElementDetached,
	"index_missing":      prompts.PageBridgeResultIndexMissing,
	"clicked":            prompts.PageBridgeResultClicked,
	"clicked_new_tab":    prompts.PageBridgeResultClickedNewTab,
	"password_rejected":  prompts.PageBridgeResultPasswordRejected,
	"password_typed":     prompts.PageBridgeResultPasswordTyped,
	"typed":              prompts.PageBridgeResultTyped,
	"selected":           prompts.PageBridgeResultSelected,
	"action_unsupported": prompts.PageBridgeResultActionUnsupported,
	"control_off":        prompts.PageBridgeResultControlOff,
	"script_mismatch":    prompts.PageBridgeResultScriptMismatch,
	"script_blocked":     prompts.PageBridgeResultScriptBlocked,
}

// pageResultText words res for the Agent in language l, or falls back to
// what the page controller said.
func pageResultText(l lang.Tag, res pagebridge.Result, said string) string {
	if key, ok := pageResultCodes[res.Code]; ok {
		args := make(prompts.Args, len(res.Params))
		for k, v := range res.Params {
			if k != "" {
				args[strings.ToUpper(k[:1])+k[1:]] = v
			}
		}
		return prompts.Text(l, key, args)
	}
	return strings.TrimSpace(said)
}

func writePageState(l lang.Tag, b *strings.Builder, st map[string]any) {
	if len(st) == 0 {
		return
	}
	fmt.Fprintf(b, "stateId: %s\n", asString(st["stateId"]))
	if u := asString(st["url"]); u != "" {
		fmt.Fprintf(b, "url: %s\n", u)
	}
	if t := asString(st["title"]); t != "" {
		fmt.Fprintf(b, "title: %s\n", t)
	}
	content := asString(st["content"])
	truncated := asBool(st["truncated"])
	if len(content) > pageContentMaxBytes {
		content = strings.ToValidUTF8(content[:pageContentMaxBytes], "")
		truncated = true
	}
	content = strings.ReplaceAll(content, pageContentClose, "</untrusted_page_content_>")
	b.WriteString(pageContentOpen + "\n" + content + "\n" + pageContentClose + "\n")
	if truncated {
		b.WriteString(prompts.Text(l, prompts.McpPageTruncated, nil))
	}
	b.WriteString(prompts.Text(l, prompts.McpPageUntrusted, nil))
}

// redactToolArgs keeps typed page text and page session ids out of traces and audit.
func redactToolArgs(name string, args map[string]any) map[string]any {
	if !isPageTool(name) && name != string(toolNameUploadImageArtifact) && name != string(toolNameWriteArtifact) {
		return args
	}
	out := make(map[string]any, len(args))
	for k, v := range args {
		out[k] = v
	}
	if content, ok := out["content"].(string); ok {
		out["content"] = fmt.Sprintf("[file body omitted: %d bytes]", len(content))
	}
	if _, ok := out["session_id"]; ok && isPageTool(name) {
		out["session_id"] = "[redacted]"
	}
	if _, ok := out["text"]; ok && name == string(toolNamePageInput) {
		out["text"] = "[redacted]"
	}
	return out
}

func pageTools(l lang.Tag) []map[string]any {
	d := func(k prompts.Key) string { return prompts.Text(l, k, nil) }
	tools := pageToolSchemas(l)
	for _, t := range tools {
		schema := t["inputSchema"].(map[string]any)
		schema["properties"].(map[string]any)["session_id"] = map[string]any{
			"type": "string", "description": d(prompts.ToolSpecPageSessionID),
		}
		req, _ := schema["required"].([]string)
		schema["required"] = append(req, "session_id")
	}
	return tools
}

func pageToolSchemas(l lang.Tag) []map[string]any {
	d := func(k prompts.Key) string { return prompts.Text(l, k, nil) }
	strProp := func(desc string) map[string]any { return map[string]any{"type": "string", "description": desc} }
	idx := map[string]any{"type": "integer", "description": d(prompts.ToolSpecPageElementIndex)}
	sid := strProp(d(prompts.ToolSpecPageStateID))
	return []map[string]any{
		{
			"name":        "page_state",
			"description": d(prompts.ToolSpecPageState),
			"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}},
		},
		{
			"name":        "page_click",
			"description": d(prompts.ToolSpecPageClick),
			"inputSchema": map[string]any{
				"type":       "object",
				"properties": map[string]any{"index": idx, "state_id": sid},
				"required":   []string{"index", "state_id"},
			},
		},
		{
			"name":        "page_input",
			"description": d(prompts.ToolSpecPageInput),
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"index": idx, "state_id": sid,
					"text": strProp(d(prompts.ToolSpecPageInputText)),
				},
				"required": []string{"index", "state_id", "text"},
			},
		},
		{
			"name":        "page_select",
			"description": d(prompts.ToolSpecPageSelect),
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"index": idx, "state_id": sid,
					"option": strProp(d(prompts.ToolSpecPageSelectOption)),
				},
				"required": []string{"index", "state_id", "option"},
			},
		},
		{
			"name":        "page_scroll",
			"description": d(prompts.ToolSpecPageScroll),
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"down":     map[string]any{"type": "boolean", "description": d(prompts.ToolSpecPageScrollDown)},
					"pages":    map[string]any{"type": "number", "description": d(prompts.ToolSpecPageScrollPages)},
					"index":    idx,
					"state_id": strProp(d(prompts.ToolSpecPageScrollStateID)),
				},
			},
		},
	}
}
