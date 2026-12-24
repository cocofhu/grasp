package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/cocofhu/grasp/kernel/i18n"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	mcpmsg "github.com/cocofhu/grasp/plugins/mcp/messages"
)

// ReferenceReader reads context the user explicitly attached to the
// current session with @. The provider authorizes every
// read.
type ReferenceReader interface {
	ReadReference(ctx context.Context, sessionID, refID string, req ConversationHistoryRequest) (ConversationHistoryPage, error)
}

type ReferenceArtifact = message.ReferenceArtifact

// ResolveArtifactReference authorizes downloading the pinned artifact revision
// through a live destination token and a reference attached to that destination.
func (h *Host) ResolveArtifactReference(ctx context.Context, sessionID, token, refID string) (string, int, error) {
	if !h.authorize(sessionID, token) {
		return "", 0, ErrUnauthorized
	}
	l := i18n.EN
	reader, ok := h.referenceReader().(interface {
		ResolveArtifactReference(ctx context.Context, l i18n.Tag, sessionID, refID string) (string, int, error)
	})
	if !ok {
		return "", 0, errors.New(i18n.Text(l, mcpmsg.ToolReferenceUnavailable, nil))
	}
	return reader.ResolveArtifactReference(ctx, l, sessionID, refID)
}

// ReferenceHintError answers a read_reference call for a reference the Agent
// reads itself (GitHub): the hint carries the commands to session instead.
type ReferenceHintError = chatref.ReferenceHintError

// referenceReader returns the configured provider when it also reads
// references; the conversation history service implements both.
func (h *Host) referenceReader() ReferenceReader {
	h.mu.RLock()
	provider := h.conversationHistory
	h.mu.RUnlock()
	reader, _ := provider.(ReferenceReader)
	return reader
}

func (h *Host) ReadReference(ctx context.Context, call toolapi.Invocation) (string, bool) {
	sessionID, token, args := call.SessionID, call.Token, call.Arguments
	if !h.authorize(sessionID, token) {
		return "read_reference failed: " + toolMessage(ErrUnauthorized), true
	}
	reader := h.referenceReader()
	if reader == nil {
		return "read_reference failed: " + i18n.Text(i18n.EN, mcpmsg.ToolReferenceUnavailable, nil), true
	}
	for key := range args {
		if key != string(historyArgRef) && key != string(historyArgView) && key != string(historyArgCursor) && key != string(historyArgLimit) {
			return fmt.Sprintf("read_reference failed: unsupported argument %q", key), true
		}
	}
	ref := asString(args["ref"])
	if ref == "" {
		return "read_reference failed: ref is required", true
	}
	req := ConversationHistoryRequest{View: message.ConversationHistoryView(asString(args["view"])), Cursor: asString(args["cursor"]), Limit: asInt(args["limit"]),
		Language: i18n.EN}
	if req.View == message.ConversationHistoryViewUnset {
		req.View = message.ConversationHistoryViewSummary
	}
	if req.View != message.ConversationHistoryViewSummary && req.View != message.ConversationHistoryViewMessages {
		return "read_reference failed: view must be summary or messages", true
	}
	if req.Limit == 0 {
		req.Limit = 20
	}
	if req.Limit < 1 || req.Limit > 50 {
		return "read_reference failed: limit must be between 1 and 50", true
	}
	page, err := reader.ReadReference(ctx, sessionID, ref, req)
	if err != nil {
		var hint *ReferenceHintError
		if errors.As(err, &hint) {
			return hint.Hint, false
		}
		return "read_reference failed: " + toolMessage(err), true
	}
	data, err := json.Marshal(page)
	if err != nil {
		return "read_reference failed: " + toolMessage(err), true
	}
	return string(data), false
}
