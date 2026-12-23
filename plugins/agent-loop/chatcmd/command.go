// Package chatcmd defines the platform's Agent chat commands.
package chatcmd

import (
	"path"
	"slices"
	"strings"
	"unicode"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/prompts"
	agentloopmsg "github.com/cocofhu/grasp/plugins/agent-loop/messages"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
)

const newChatArgument = "chat"

const (
	New     = message.ContextCommandNew
	Compact = message.ContextCommandCompact
	Skill   = "skill"
)

type Command struct {
	Name   string
	Skill  string `json:",omitempty"`
	Prompt string `json:",omitempty"`
}

func (c Command) ChangesContext() bool {
	return c.Name == New || c.Name == Compact
}

func cutWord(text string) (string, string) {
	text = strings.TrimSpace(text)
	if i := strings.IndexFunc(text, unicode.IsSpace); i >= 0 {
		return text[:i], strings.TrimSpace(text[i:])
	}
	return text, ""
}

func Parse(text string) Command {
	if !strings.HasPrefix(strings.TrimSpace(text), "/") {
		return Command{}
	}
	name, args := cutWord(text)
	switch name {
	case "/new":
		if args == "" || args == newChatArgument {
			return Command{Name: New}
		}
	case "/compact":
		if args == "" {
			return Command{Name: Compact}
		}
	case "/skill":
		skill, prompt := cutWord(args)
		return Command{Name: Skill, Skill: skill, Prompt: prompt}
	}
	return Command{}
}

var (
	ErrAttachments   = prompts.NewError(agentloopmsg.CommandAttachments, nil)
	ErrSkillRequired = prompts.NewError(agentloopmsg.CommandSkillRequired, nil)
)

func (c Command) Validate(hasAttachments bool) error {
	if c.ChangesContext() && hasAttachments {
		return ErrAttachments
	}
	if c.Name == Skill {
		if c.Skill == "" {
			return ErrSkillRequired
		}
		if !ValidSkillName(c.Skill) {
			return UnknownSkill(c.Skill)
		}
	}
	return nil
}

func UnknownSkill(name string) error {
	return prompts.NewError(agentloopmsg.CommandSkillUnknown, prompts.Args{"Skill": name})
}

func ValidSkillName(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsAny(name, "/\\") &&
		strings.IndexFunc(name, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) < 0
}

func SkillNames(paths []string) []string {
	var names []string
	for _, file := range paths {
		rel, ok := strings.CutPrefix(file, "skills/")
		if !ok {
			continue
		}
		name, ok := strings.CutSuffix(rel, "/SKILL.md")
		if ok && ValidSkillName(name) {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return slices.Compact(names)
}

// WithSkill prepends the instruction to use skill name, in the Agent's
// language l.
func WithSkill(l lang.Tag, configRoot, name, prompt string) string {
	root := path.Join(configRoot, "skills", name)
	instruction := prompts.Text(l, agentloopmsg.CommandSkill, prompts.Args{"Name": name, "Path": path.Join(root, "SKILL.md"), "Root": root})
	return strings.TrimSpace(instruction + "\n\n" + prompt)
}
