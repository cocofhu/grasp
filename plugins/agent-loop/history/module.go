// Package history reads conversation history and references authorized by the active session.
package history

import (
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/plugins/agent-loop/history/internal/app"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/transcript"
	conversationturn "github.com/cocofhu/grasp/plugins/conversation/records/api/turn"
	"github.com/cocofhu/grasp/plugins/storage/blob"
)

type Service = app.ConversationHistoryService
type ScopeSource = app.ConversationScopeSource

func New(reader transcript.Reader, binding ScopeSource) *Service { return app.New(reader, binding) }

// ContextPreamble loads the text and attachments used to resume a Conversation turn.
func ContextPreamble(reader transcript.Reader, l lang.Tag, sessionID, exceptMessageID, header, contextID string, compact bool,
	renderIndex func(lang.Tag, []chatref.Reference) string) (string, []blob.PromptImage, error) {
	return app.ReadContextPreamble(reader, l, sessionID, exceptMessageID, header, contextID, compact, renderIndex)
}

// ReferenceInstructions renders the saved user instructions for a pinned conversation.
func ReferenceInstructions(l lang.Tag, rows []conversationturn.Instruction, budget int, refID string) string {
	return app.RenderUserInstructions(l, rows, budget, app.ReferenceReadTool(refID))
}
