package chatcmd

import (
	"fmt"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/lang"
)

func TestWithSkillLanguage(t *testing.T) {
	want := fmt.Sprintf("本轮请使用 skill %q。先阅读 %q，按其中的指引处理本轮任务。skill 中的相对路径以 %q 为基准。\n\n做这个",
		"review", "/root/.cursor/skills/review/SKILL.md", "/root/.cursor/skills/review")
	if got := WithSkill(lang.ZH, "/root/.cursor", "review", "做这个"); got != want {
		t.Fatalf("zh = %q\nwant %q", got, want)
	}
	got := WithSkill(lang.EN, "/root/.cursor", "review", "do it")
	if !strings.HasPrefix(got, `Use the skill "review" for this turn. Read "/root/.cursor/skills/review/SKILL.md" first`) || !strings.HasSuffix(got, "\n\ndo it") {
		t.Fatalf("en = %q", got)
	}
}
