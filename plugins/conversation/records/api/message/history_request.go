package message

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/cocofhu/grasp/kernel/i18n"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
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

const (
	defaultHistoryLimit = 20
	maxHistoryLimit     = 50
)

var (
	errHistoryView  = errors.New("view must be summary or messages")
	errHistoryLimit = errors.New("limit must be between 1 and 50")
)

// Normalize applies the same page defaults to tool and in-process reads.
func (r *ConversationHistoryRequest) Normalize() error {
	if r.View == ConversationHistoryViewUnset {
		r.View = ConversationHistoryViewSummary
	}
	if r.View != ConversationHistoryViewSummary && r.View != ConversationHistoryViewMessages {
		return errHistoryView
	}
	if r.Limit == 0 {
		r.Limit = defaultHistoryLimit
	}
	if r.Limit < 1 || r.Limit > maxHistoryLimit {
		return errHistoryLimit
	}
	return nil
}

// ParseToolArguments accepts only pagination fields. The caller's authorized
// session or attached reference is the sole source of scope.
func (r *ConversationHistoryRequest) ParseToolArguments(args map[string]any) error {
	for key := range args {
		switch historyArg(key) {
		case historyArgView, historyArgCursor, historyArgLimit:
		default:
			return fmt.Errorf("unsupported argument %q", key)
		}
	}
	view, _ := args[string(historyArgView)].(string)
	if _, present := args[string(historyArgView)]; present && view == "" {
		return errHistoryView
	}
	cursor, valid := args[string(historyArgCursor)].(string)
	if _, present := args[string(historyArgCursor)]; present && !valid {
		return errors.New("cursor must be a string")
	}
	req := ConversationHistoryRequest{View: ConversationHistoryView(view), Cursor: cursor, Language: i18n.EN}
	if raw, present := args[string(historyArgLimit)]; present {
		// Only an omitted limit may select the default.
		req.Limit = historyLimit(raw)
		if req.Limit == 0 {
			return errHistoryLimit
		}
	}
	if err := req.Normalize(); err != nil {
		return err
	}
	*r = req
	return nil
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
