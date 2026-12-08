package services

import (
	"errors"
	"testing"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/chatcmd"
	"github.com/cocofhu/grasp/internal/models"
)

func TestSoloCommandValidation(t *testing.T) {
	solo := &SoloService{}
	for _, tc := range []struct {
		turn  soloTurn
		code  apperr.Code
		cause error
	}{
		{soloTurn{Text: "/skill"}, "skill_required", chatcmd.ErrSkillRequired},
		{soloTurn{Text: "/skill ../private"}, "skill_not_found", nil},
		{soloTurn{Text: "/new", Images: []models.PromptImage{{Name: "draft"}}}, "command_has_attachments", chatcmd.ErrAttachments},
		{soloTurn{Text: "/new", PreviewShared: true}, "command_context_shared", chatcmd.ErrSharedContext},
	} {
		var rejection *SoloError
		err := solo.prepareSoloCommand("agent", &tc.turn, false)
		if !errors.As(err, &rejection) || rejection.Code != tc.code {
			t.Fatalf("%q: expected %s, got %v", tc.turn.Text, tc.code, err)
		}
		if tc.cause != nil && !errors.Is(err, tc.cause) {
			t.Fatalf("%q: expected cause %v, got %v", tc.turn.Text, tc.cause, err)
		}
	}
}
