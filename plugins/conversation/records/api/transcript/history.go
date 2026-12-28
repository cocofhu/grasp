// Package transcript exposes the saved conversation data used by History.
package transcript

import (
	"context"
	"encoding/json"
	"time"

	"github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	conversationturn "github.com/cocofhu/grasp/plugins/conversation/records/api/turn"
	"github.com/cocofhu/grasp/plugins/storage/blob"
)

// Reader resolves the live session, attached references and bounded transcript
// windows. A caller never supplies raw SQL, row models or a database handle.
type Reader interface {
	BoundHistorySession(ctx context.Context, sessionID string, sandboxID uint, agent string) (*Session, error)
	ReadReferenceTarget(ctx context.Context, userID, target string) (api.ReferenceTarget, error)
	AttachedReference(ctx context.Context, sessionID, contextID, refID string) (*chatref.Reference, error)
	HistoryPage(ctx context.Context, query Query) (Page, error)
	HistoryPreamble(ctx context.Context, sessionID, contextID, exclude string, limit int) (Preamble, error)
}

type Session struct {
	ID, UserID, ContextID, Title string
	ProjectID, ChatID            string
	ChatVersion                  uint64
}

type Query struct {
	SessionID, ContextID string
	SnapshotID, BeforeID string
	Limit                int
	IncludeInstructions  bool
}

// Page contains the newest rows first. Its snapshot ID is empty for an empty history.
type Page struct {
	SnapshotID   string
	Instructions []conversationturn.Instruction
	Messages     []Message
}

type Preamble struct {
	Recent       []Message
	Instructions []conversationturn.Instruction
	References   []chatref.Reference
	Total        int64
}

// Message carries only the fields used to render history and resume prompts.
type Message struct {
	ID          string
	Role        message.ConversationMessageRole
	Content     string
	Annotations []message.ReactAnnotation
	Status      message.ConversationMessageStatus
	Error       string
	Images      []blob.PromptImage
	Files       []attachments.ArtifactAttachment
	Events      []json.RawMessage
	CreatedAt   time.Time
}
