// Package tools declares the session-scoped application preview tool.
package tools

import (
	"context"

	"github.com/cocofhu/grasp/kernel/i18n"
	"github.com/cocofhu/grasp/plugins/agent/api/grants"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	mcpmsg "github.com/cocofhu/grasp/plugins/mcp/messages"
	previewmsg "github.com/cocofhu/grasp/plugins/preview/messages"
)

type Host interface {
	RequireSession(sessionID, token string) error
	ActiveCaps(sessionID string) *grants.AgentCapabilities
}

type Inputs struct {
	SetPreview toolapi.Handler `cap:"preview.set-preview"`
}

func Bind(host Host, in Inputs) []toolapi.Tool {
	setPreview := func(ctx context.Context, call toolapi.Invocation) (string, bool) {
		if err := host.RequireSession(call.SessionID, call.Token); err != nil {
			return "set_preview failed: " + i18n.Message(i18n.EN, err), true
		}
		if !host.ActiveCaps(call.SessionID).CanPreview() {
			return i18n.Text(i18n.EN, mcpmsg.McpToolDenied, i18n.Args{"Tool": grants.ToolSetPreview}), true
		}
		if in.SetPreview == nil {
			return "set_preview failed: " + i18n.Text(i18n.EN, previewmsg.PreviewSandboxNotReady, nil), true
		}
		return in.SetPreview(ctx, call)
	}
	return []toolapi.Tool{
		{Name: grants.ToolSetPreview, Group: toolapi.Base, Call: setPreview, Metadata: declareSetPreview},
	}
}

func declareSetPreview(l i18n.Tag) map[string]any {
	d := func(k i18n.Key) string { return i18n.Text(l, k, nil) }
	return map[string]any{
		"description": d(previewmsg.ToolSpecSetPreview),
		"inputSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"port":  map[string]any{"type": "integer", "description": d(previewmsg.ToolSpecSetPreviewPort)},
				"path":  toolapi.StringProperty(d(previewmsg.ToolSpecSetPreviewPath)),
				"url":   toolapi.StringProperty(d(previewmsg.ToolSpecSetPreviewURL)),
				"label": toolapi.StringProperty(d(previewmsg.ToolSpecSetPreviewLabel)),
			},
		},
	}
}
