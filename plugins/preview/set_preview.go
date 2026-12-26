package preview

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/cocofhu/grasp/kernel/i18n"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	previewmsg "github.com/cocofhu/grasp/plugins/preview/messages"
)

// SetPreview registers one application for the session authorized by the tool provider.
func (s *Service) SetPreview(ctx context.Context, call toolapi.Invocation) (string, bool) {
	if s == nil {
		return "set_preview failed: " + i18n.Text(i18n.EN, previewmsg.PreviewSandboxNotReady, nil), true
	}
	sessionID, args := call.SessionID, call.Arguments
	portRaw, hasPort := args["port"]
	urlRaw := strings.TrimSpace(argumentString(args["url"]))
	hasURL := urlRaw != ""
	if hasPort == hasURL {
		return i18n.Text(i18n.EN, previewmsg.PreviewPortOrURL, nil), true
	}
	path, isString := args["path"].(string)
	if _, supplied := args["path"]; supplied && (!isString || hasURL) {
		return "set_preview failed: path must be a string used with port", true
	}
	label := argumentString(args["label"])
	if hasURL {
		display, err := s.setPreviewURL(ctx, sessionID, urlRaw, label)
		if err != nil {
			return "set_preview failed: " + i18n.Message(i18n.EN, err), true
		}
		return i18n.Text(i18n.EN, previewmsg.PreviewURLOk, i18n.Args{"URL": display}), false
	}
	port, err := parsePreviewPort(portRaw)
	if err != nil {
		return "set_preview failed: " + i18n.Message(i18n.EN, err), true
	}
	reg, err := s.setPreviewPort(ctx, sessionID, port, label, path)
	if err != nil {
		return "set_preview failed: " + i18n.Message(i18n.EN, err), true
	}
	return previewPortResult(i18n.EN, reg), false
}

func argumentString(v any) string {
	if v == nil {
		return ""
	}
	return fmt.Sprint(v)
}

func parsePreviewPort(v any) (int, error) {
	switch t := v.(type) {
	case json.Number:
		return toolapi.ExactJSONInt(t)
	case float64:
		return int(t), nil
	case int:
		return t, nil
	case int64:
		return int(t), nil
	case string:
		n, err := strconv.Atoi(strings.TrimSpace(t))
		if err != nil {
			return 0, fmt.Errorf("invalid port")
		}
		return n, nil
	default:
		return 0, fmt.Errorf("port is required")
	}
}
