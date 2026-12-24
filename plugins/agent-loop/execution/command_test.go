package conversationops

import (
	"errors"
	"testing"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	agentloopcodes "github.com/cocofhu/grasp/plugins/agent-loop/api/errcodes"
	"github.com/cocofhu/grasp/plugins/agent-loop/chatcmd"
)

func TestPrepareSkillUsesConfiguredFiles(t *testing.T) {
	skills := func() []string {
		return chatcmd.SkillNames([]string{
			"README.md", "skills/review/SKILL.md", "skills/draft/README.md",
			"skills/other/name/SKILL.md", "skills/../SKILL.md",
		})
	}
	turn := &Turn{Text: "/skill review check this"}
	if err := PrepareCommand(turn, false, skills); err != nil || turn.Command.Skill != "review" || turn.Command.Prompt != "check this" {
		t.Fatalf("configured command = %+v, %v", turn.Command, err)
	}
	for _, name := range []string{"rev", "draft", "missing", "..", "other/name"} {
		err := PrepareCommand(&Turn{Text: "/skill " + name}, false, skills)
		var coded *apperr.Error
		if !errors.As(err, &coded) || coded.Code != agentloopcodes.SkillNotFound {
			t.Errorf("unavailable skill %q: %v", name, err)
		}
	}
}
