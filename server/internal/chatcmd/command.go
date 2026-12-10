// Package chatcmd defines the platform's Agent chat commands.
package chatcmd

import (
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
)

const newChatArgument = "chat"

const (
	New     = models.ContextCommandNew
	Compact = models.ContextCommandCompact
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
	ErrAttachments   = prompts.NewError(prompts.CommandAttachments, nil)
	ErrSkillRequired = prompts.NewError(prompts.CommandSkillRequired, nil)
	ErrSharedContext = prompts.NewError(prompts.CommandSharedContext, nil)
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
	return prompts.NewError(prompts.CommandSkillUnknown, prompts.Args{"Skill": name})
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

func InstalledSkill(name string, configHomes ...string) bool {
	if !ValidSkillName(name) {
		return false
	}
	for _, home := range configHomes {
		if home != "" && installedSkillIn(home, name) {
			return true
		}
	}
	return false
}

func installedSkillIn(home, name string) bool {
	config, err := os.OpenRoot(home)
	if err != nil {
		return false
	}
	defer func() { _ = config.Close() }()
	skills, err := config.OpenRoot("skills")
	if err != nil {
		return false
	}
	defer func() { _ = skills.Close() }()
	entries, err := fs.ReadDir(skills.FS(), ".")
	if err != nil {
		return false
	}
	for _, entry := range entries {
		if entry.Name() == name {
			info, err := skills.Stat(filepath.Join(entry.Name(), "SKILL.md"))
			return err == nil && info.Mode().IsRegular()
		}
	}
	return false
}

// WithSkill prepends the instruction to use skill name, in the Agent's
// language l.
func WithSkill(l lang.Tag, configRoot, name, prompt string) string {
	root := path.Join(configRoot, "skills", name)
	instruction := prompts.Text(l, prompts.CommandSkill, prompts.Args{"Name": name, "Path": path.Join(root, "SKILL.md"), "Root": root})
	return strings.TrimSpace(instruction + "\n\n" + prompt)
}

// Scheduled acknowledges a context command, in language l.
func Scheduled(l lang.Tag, name string) string {
	if name == New {
		return prompts.Text(l, prompts.CommandScheduledNew, nil)
	}
	return prompts.Text(l, prompts.CommandScheduledCompact, nil)
}
