package conversationops

import (
	"errors"
	"fmt"
	"net/http"
	"slices"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	agentloopcodes "github.com/cocofhu/grasp/plugins/agent-loop/api/errcodes"
	"github.com/cocofhu/grasp/plugins/agent-loop/chatcmd"
)

// PrepareCommand records parsed intent on the turn before it is queued.
func PrepareCommand(turn *Turn, hasReferences bool, configuredSkills func() []string) error {
	command := chatcmd.Parse(turn.Text)
	err := command.Validate(hasReferences || len(turn.Images) != 0 || len(turn.Annotations) != 0 || len(turn.References) != 0)
	switch {
	case errors.Is(err, chatcmd.ErrAttachments):
		return apperr.Wrap(err, http.StatusBadRequest, agentloopcodes.CommandHasAttachments,
			"context commands must be sent without attachments, references or annotations", nil)
	case errors.Is(err, chatcmd.ErrSkillRequired):
		return apperr.Wrap(err, http.StatusBadRequest, agentloopcodes.SkillRequired, "/skill requires a skill name", nil)
	}
	if command.Name == chatcmd.Skill {
		if err != nil || !slices.Contains(configuredSkills(), command.Skill) {
			return apperr.Wrap(chatcmd.UnknownSkill(command.Skill), http.StatusBadRequest, agentloopcodes.SkillNotFound,
				fmt.Sprintf("agent has no skill named %q", command.Skill), map[string]any{"skill": command.Skill})
		}
	}
	turn.Command = command
	return nil
}
