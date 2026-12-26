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

// SetReferenceReader supplies the lookup shared by read_reference and HTTP downloads.
func (h *Host) SetReferenceReader(reader ReferenceReader) {
	h.mu.Lock()
	h.referenceReader = reader
	h.mu.Unlock()
}

// LookupAttached requires a live token for the destination before accessing its history.
func (h *Host) LookupAttached(ctx context.Context, sessionID, token, refID string) (chatref.Attached, error) {
	if err := h.RequireSession(sessionID, token); err != nil {
		return chatref.Attached{}, err
	}
	h.mu.RLock()
	reader := h.referenceReader
	h.mu.RUnlock()
	if reader == nil {
		return chatref.Attached{}, errors.New(i18n.Text(i18n.EN, mcpmsg.ToolReferenceUnavailable, nil))
	}
	return reader.LookupAttached(ctx, i18n.EN, sessionID, refID)
}
