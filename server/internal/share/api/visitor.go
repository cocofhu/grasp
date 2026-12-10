package api

import (
	"context"
	"time"
)

// VisitorConversation holds one visitor's transcript and the metadata needed
// to resume and persist it. It uses the caller's existing message type.
type VisitorConversation[Message any] struct {
	ID           uint      `json:"id"`
	LinkID       string    `json:"linkId"`
	Lane         string    `json:"lane"`
	RunID        string    `json:"runId"`
	NodeID       string    `json:"nodeId"`
	ChatID       string    `json:"chatId"`
	Messages     []Message `json:"turns"`
	HistoryLen   int       `json:"historyLen"`
	LastActiveAt time.Time `json:"lastActiveAt"`
	CreatedAt    time.Time `json:"createdAt"`
}

// Turns returns an empty slice for a transcript with no messages.
func (c VisitorConversation[Message]) Turns() []Message {
	if c.Messages == nil {
		return []Message{}
	}
	return c.Messages
}

// Visitors is the storage contract for visitor conversations and lane cleanup.
type Visitors[Message any] interface {
	Load(ctx context.Context, linkID, lane string) (VisitorConversation[Message], error)
	Insert(ctx context.Context, conversation VisitorConversation[Message]) (VisitorConversation[Message], error)
	Save(ctx context.Context, conversation VisitorConversation[Message]) error
	ClearChatID(ctx context.Context, linkID, lane string) error
	LinkIDsForTokenHashes(ctx context.Context, tokenHashes []string) ([]string, error)
	OpenLinkIDs(ctx context.Context, ids []string, now time.Time) (map[string]bool, error)
}
