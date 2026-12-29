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
	Sender      string
	Admitted    bool
	Claim       string
	ID          string
	Text        string
	Images      []blob.PromptImage
	Annotations []message.ReactAnnotation
	References  []chatref.Reference
}

type SavedUser struct {
	ID         string
	ContextID  string
	References []chatref.Reference
}

type TurnResult struct {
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
