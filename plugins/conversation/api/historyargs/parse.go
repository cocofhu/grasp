// Package historyargs decodes the pagination fields shared by history and reference tools.
package historyargs

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/cocofhu/grasp/kernel/i18n"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
)

// historyArg identifies a field accepted when reading history or a reference.
//
//grasp:enum
type historyArg string

const (
	historyArgView   historyArg = "view"
	historyArgCursor historyArg = "cursor"
	historyArgLimit  historyArg = "limit"
)

// Parse accepts only pagination fields. The authorized session or attached
// reference determines the scope of the read.
func Parse(args map[string]any) (message.ConversationHistoryRequest, error) {
	for key := range args {
		switch historyArg(key) {
		case historyArgView, historyArgCursor, historyArgLimit:
		default:
			return message.ConversationHistoryRequest{}, fmt.Errorf("unsupported argument %q", key)
		}
	}
	view, _ := args[string(historyArgView)].(string)
	if _, present := args[string(historyArgView)]; present && view == "" {
		return message.ConversationHistoryRequest{}, message.ErrHistoryView
	}
	cursor, valid := args[string(historyArgCursor)].(string)
	if _, present := args[string(historyArgCursor)]; present && !valid {
		return message.ConversationHistoryRequest{}, errors.New("cursor must be a string")
	}
	req := message.ConversationHistoryRequest{View: message.ConversationHistoryView(view), Cursor: cursor, Language: i18n.EN}
	if raw, present := args[string(historyArgLimit)]; present {
		// Only an omitted limit may select the default.
		req.Limit = historyLimit(raw)
		if req.Limit == 0 {
			return message.ConversationHistoryRequest{}, message.ErrHistoryLimit
		}
	}
	if err := req.Normalize(); err != nil {
		return message.ConversationHistoryRequest{}, err
	}
	return req, nil
}

func historyLimit(raw any) int {
	switch n := raw.(type) {
	case json.Number:
		limit, err := toolapi.ExactJSONInt(n)
		if err == nil {
			return limit
		}
	case float64:
		if float64(int(n)) == n {
			return int(n)
		}
	case int:
		return n
	}
	return 0
}
