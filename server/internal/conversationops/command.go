package conversationops

import (
	"errors"
	"fmt"
	"net/http"
	"slices"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/chatcmd"
)

// PrepareCommand records parsed intent on the turn before it is queued.
func PrepareCommand(turn *Turn, hasReferences bool, configuredSkills func() []string) error {
	command := chatcmd.Parse(turn.Text)
	if command.ChangesContext() && turn.PreviewShared {
		return apperr.Wrap(chatcmd.ErrSharedContext, http.StatusForbidden, apperr.CommandContextShared,
			"context commands are unavailable in a shared conversation", nil)
	}
	err := command.Validate(hasReferences || len(turn.Images) != 0 || len(turn.Annotations) != 0 || len(turn.References) != 0)
	switch {
	case errors.Is(err, chatcmd.ErrAttachments):
		return apperr.Wrap(err, http.StatusBadRequest, apperr.CommandHasAttachments,
			"context commands must be sent without attachments, references or annotations", nil)
	case errors.Is(err, chatcmd.ErrSkillRequired):
		return apperr.Wrap(err, http.StatusBadRequest, apperr.SkillRequired, "/skill requires a skill name", nil)
	}
	if command.Name == chatcmd.Skill {
		if err != nil || !slices.Contains(configuredSkills(), command.Skill) {
			return apperr.Wrap(chatcmd.UnknownSkill(command.Skill), http.StatusBadRequest, apperr.SkillNotFound,
				fmt.Sprintf("agent has no skill named %q", command.Skill), map[string]any{"skill": command.Skill})
		}
	}
	turn.Command = command
	return nil
}
