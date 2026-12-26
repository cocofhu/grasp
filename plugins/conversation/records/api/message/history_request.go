package message

import "errors"

const (
	defaultHistoryLimit = 20
	maxHistoryLimit     = 50
)

var (
	ErrHistoryView  = errors.New("view must be summary or messages")
	ErrHistoryLimit = errors.New("limit must be between 1 and 50")
)

// Normalize applies the same page defaults to tool and in-process reads.
func (r *ConversationHistoryRequest) Normalize() error {
	if r.View == ConversationHistoryViewUnset {
		r.View = ConversationHistoryViewSummary
	}
	if r.View != ConversationHistoryViewSummary && r.View != ConversationHistoryViewMessages {
		return ErrHistoryView
	}
	if r.Limit == 0 {
		r.Limit = defaultHistoryLimit
	}
	if r.Limit < 1 || r.Limit > maxHistoryLimit {
		return ErrHistoryLimit
	}
	return nil
}
