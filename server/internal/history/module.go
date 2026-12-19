// Package history reads conversation history and references authorized by the active session or Session.
package history

import (
	"github.com/cocofhu/grasp/internal/history/internal/app"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/solo/api/transcript"
	soloturn "github.com/cocofhu/grasp/internal/solo/api/turn"
)

type Service = app.ConversationHistoryService
type ScopeSource = app.ConversationScopeSource

func New(reader transcript.Reader, binding ScopeSource) *Service { return app.New(reader, binding) }

// ContextPreamble loads the text and attachments used to resume a Solo turn.
func ContextPreamble(reader transcript.Reader, l lang.Tag, sessionID, exceptMessageID, header, contextID string, compact bool,
	renderIndex func(lang.Tag, []models.MessageReference) string) (string, []models.PromptImage, error) {
	return app.ReadContextPreamble(reader, l, sessionID, exceptMessageID, header, contextID, compact, renderIndex)
}

// ReferenceInstructions renders the saved user instructions for a pinned conversation.
func ReferenceInstructions(l lang.Tag, rows []soloturn.Instruction, budget int, refID string) string {
	return app.RenderUserInstructions(l, rows, budget, app.ReferenceReadTool(refID))
}
