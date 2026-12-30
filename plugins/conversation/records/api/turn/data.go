// Package turn describes the inputs and results of a single conversation turn.
package turn

import (
	"encoding/json"

	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/storage/blob"
	"github.com/cocofhu/grasp/plugins/usage/api/tokens"
)

type UserTurn struct {
	// For a command, only its optional user-supplied body may name the chat.
	CommandPrompt *string
	Sender        string
	Admitted      bool
	Claim         string
	ID            string
	Text          string
	Images        []blob.PromptImage
	Annotations   []message.ReactAnnotation
	References    []chatref.Reference
}

// TitleText excludes a command and its arguments without changing history.
func (u UserTurn) TitleText() string {
	if u.CommandPrompt != nil {
		return *u.CommandPrompt
	}
	return u.Text
}

type SavedUser struct {
	// Refresh an open parent when the first published text named a side chat.
	TitleSourceID string
	ID            string
	ContextID     string
	References    []chatref.Reference
}

type TurnResult struct {
	Compaction *Compaction
	// Only the original binding can name the session, including on replay.
	SessionTitle string
	ChatID       string
	ChatVersion  uint64
	Claim        string
	ContextID    string
	Execution    *message.ChatExecution
	Text         string
	Events       []json.RawMessage
	Usage        *tokens.TokenUsage
	ByModel      tokens.TokenUsageByModel
	Status       message.ConversationMessageStatus
	ErrorText    string
	Failed       bool
	ResetContext bool
}

type Instruction struct {
	ID          string
	Content     string
	Annotations []message.ReactAnnotation
}
