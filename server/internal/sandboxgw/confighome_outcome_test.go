package sandboxgw

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode"

	"github.com/cocofhu/grasp/internal/lang"
)

func TestOmitOutcomeRuleStripsCompletionSection(t *testing.T) {
	HomeBaseDir = ""
	dir, err := BuildConfigHome(ConfigHomeSpec{
		IncludeGraspTool: true,
		OmitOutcomeRule:  true,
	})
	if err != nil {
		t.Fatalf("BuildConfigHome: %v", err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })

	storeBody, err := os.ReadFile(filepath.Join(dir, "rules/grasp-tool.md"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(storeBody), "node_complete") {
		t.Fatalf("clarify grasp-tool.md must not mention node_complete:\n%s", storeBody)
	}
	if strings.Contains(string(storeBody), "完成标记") {
		t.Fatalf("clarify grasp-tool.md must omit 完成标记 section:\n%s", storeBody)
	}

}

func TestGraspToolKeepsOutcomeSectionByDefault(t *testing.T) {
	HomeBaseDir = ""
	dir, err := BuildConfigHome(ConfigHomeSpec{IncludeGraspTool: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	body, err := os.ReadFile(filepath.Join(dir, "rules/grasp-tool.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), "node_complete") {
		t.Fatal("auto Agent grasp-tool.md must keep node_complete section")
	}
}

func TestEnglishConfigHomeUsesEnglishAssets(t *testing.T) {
	HomeBaseDir = ""
	dir, err := BuildConfigHome(ConfigHomeSpec{Language: lang.EN, IncludeGraspTool: true, OmitOutcomeRule: true, EmbeddedSkills: []string{"skills/live-variants"}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	for _, rel := range []string{"rules/base.md", "rules/grasp-tool.md", "skills/live-variants/SKILL.md", "skills/live-variants/reference/bolder.md"} {
		b, err := os.ReadFile(filepath.Join(dir, rel))
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range string(b) {
			if unicode.Is(unicode.Han, r) {
				t.Fatalf("%s is not English:\n%s", rel, b)
			}
		}
	}
	body, _ := os.ReadFile(filepath.Join(dir, "rules/grasp-tool.md"))
	if strings.Contains(string(body), "node_complete") || strings.Contains(string(body), "Completion mark") {
		t.Fatalf("English clarify grasp-tool.md must omit the completion-mark section:\n%s", body)
	}
	if !strings.Contains(string(body), "## Product contract") {
		t.Fatalf("sections around the completion mark must stay:\n%s", body)
	}
	if _, err := os.Stat(filepath.Join(dir, "en")); !os.IsNotExist(err) {
		t.Fatal("the English asset tree must not be copied into the config home")
	}
}
