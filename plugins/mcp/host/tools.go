package mcp

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/cocofhu/grasp/kernel/i18n"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	mcpmsg "github.com/cocofhu/grasp/plugins/mcp/messages"
)

// runTool enforces session grants before dispatching the built-in tool.
func (h *Host) runTool(ctx context.Context, sessionID, token, name string, args map[string]any) (string, bool) {
	tool, ok := h.tools.Lookup(toolapi.ToolName(name))
	if !ok {
		return "unknown tool: " + name, true
	}
	p, reason := h.access(ctx, sessionID, token, true)
	if reason != "" || !p.caps.HasTool(name) {
		return i18n.Text(i18n.EN, mcpmsg.McpToolDenied, i18n.Args{"Tool": name}), true
	}
	file, binary := ctx.Value(uploadKey{}).(upload)
	if name != string(toolNameSendArtifact) && binary != (name == string(toolNameRegisterArtifact)) {
		return "artifact registration requires a Runner file stream", true
	}
	if err := ctx.Err(); err != nil {
		return err.Error(), true
	}
	// Local namespaces resolve grants separately. The platform source
	// already rechecks the operation after resolving live grants.
	if !p.platform && h.resolveScope(sessionID).check(token) != "" {
		return ErrUnauthorized.Error(), true
	}
	call := toolapi.Invocation{SessionID: sessionID, Token: token, Restricted: p.restricted, HasTool: p.caps.HasTool, Arguments: args, Body: file.body, Size: file.size}
	if name == string(toolNameGetArtifact) {
		if _, ref := args["ref"]; ref && !call.HasTool(string(toolNameReadReference)) {
			return ErrUnauthorized.Error(), true
		}
		if stream, ok := ctx.Value(downloadKey{}).(*download); ok {
			call.Download = stream.send
		}
	}
	return tool.Call(p.ctx, call)
}

func asString(v any) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return fmt.Sprint(v)
}

func mustJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}
