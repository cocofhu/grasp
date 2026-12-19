package session

import (
	"errors"
	"testing"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/chatcmd"
	"github.com/cocofhu/grasp/internal/models"
)

func TestConversationCommandValidation(t *testing.T) {
	conversation := &ConversationService{}
	for _, tc := range []struct {
		turn  conversationTurn
		code  apperr.Code
		cause error
	}{
		{conversationTurn{Text: "/skill"}, "skill_required", chatcmd.ErrSkillRequired},
		{conversationTurn{Text: "/skill ../private"}, "skill_not_found", nil},
		{conversationTurn{Text: "/new", Images: []models.PromptImage{{Name: "draft"}}}, "command_has_attachments", chatcmd.ErrAttachments},
		{conversationTurn{Text: "/new", PreviewShared: true}, "command_context_shared", chatcmd.ErrSharedContext},
	} {
		var rejection *ConversationError
		err := conversation.prepareConversationCommand("agent", &tc.turn, false)
		if !errors.As(err, &rejection) || rejection.Code != tc.code {
			t.Fatalf("%q: expected %s, got %v", tc.turn.Text, tc.code, err)
		}
		if tc.cause != nil && !errors.Is(err, tc.cause) {
			t.Fatalf("%q: expected cause %v, got %v", tc.turn.Text, tc.cause, err)
		}
	}
}
