package mcp

import (
	"context"
	"errors"

	"github.com/cocofhu/grasp/kernel/i18n"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	mcpmsg "github.com/cocofhu/grasp/plugins/mcp/messages"
)

type ReferenceReader interface {
	LookupAttached(context.Context, i18n.Tag, string, string) (chatref.Attached, error)
}

// LookupAttached requires a live token for the destination before accessing its history.
func (h *Host) LookupAttached(ctx context.Context, sessionID, token, refID string) (chatref.Attached, error) {
	if !h.authorize(sessionID, token) {
		return chatref.Attached{}, ErrUnauthorized
	}
	reader := h.referenceReader()
	if reader == nil {
		return chatref.Attached{}, errors.New(i18n.Text(i18n.EN, mcpmsg.ToolReferenceUnavailable, nil))
	}
	return reader.LookupAttached(ctx, i18n.EN, sessionID, refID)
}

// referenceReader returns the configured provider when it also reads
// references; the conversation history service implements both.
func (h *Host) referenceReader() ReferenceReader {
	h.mu.RLock()
	provider := h.conversationHistory
	h.mu.RUnlock()
	reader, _ := provider.(ReferenceReader)
	return reader
}
