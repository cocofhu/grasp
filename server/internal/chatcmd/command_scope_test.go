package chatcmd

import (
	"path/filepath"
	"slices"
	"testing"
)

func TestExplicitContextAndSkillCommands(t *testing.T) {
	if cmd := Parse(" /compact "); cmd.Name != Compact || cmd.Validate(true) != ErrAttachments {
		t.Fatalf("compact: %+v", cmd)
	}
	for _, text := range []string{"/compact silently", "/new project", "/unregistered"} {
		if got := Parse(text); got != (Command{}) {
			t.Fatalf("interpreted ordinary message as command: %+v", got)
		}
	}
	names := SkillNames([]string{"skills/build/SKILL.md", "outside/secret/SKILL.md", "skills/build/SKILL.md", "skills/nested/other/SKILL.md", "skills/qa/SKILL.md"})
	if !slices.Equal(names, []string{"build", "qa"}) {
		t.Fatalf("skills %q", names)
	}
	dir := t.TempDir()
	for _, name := range []string{"..", "missing", "other/name"} {
		if InstalledSkill(name, "", filepath.Join(dir, "unknown"), dir) {
			t.Fatalf("unavailable %q skill accepted", name)
		}
	}
}
