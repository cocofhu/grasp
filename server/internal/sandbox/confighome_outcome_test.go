package sandbox

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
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

func TestStripOutcomeRuleSection(t *testing.T) {
	in := "## 强制产物\nbody\n\n## 完成标记 (node_complete,强制)\nsecret\n\n## 结构化产物\nkeep\n"
	got := string(stripOutcomeRuleSection(lang.ZH, []byte(in)))
	if strings.Contains(got, "node_complete") || strings.Contains(got, "secret") {
		t.Fatalf("section not stripped: %q", got)
	}
	if !strings.Contains(got, "## 结构化产物") {
		t.Fatalf("following section lost: %q", got)
	}
}

// Every platform rule and skill has an English translation at the same
// relative path, and the translations carry no Chinese.
func TestEnglishPlatformAssetsMirrorChinese(t *testing.T) {
	files := func(root string, skip string) []string {
		var out []string
		err := fs.WalkDir(skillAssets, root, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if p == skip {
					return fs.SkipDir
				}
				return nil
			}
			out = append(out, strings.TrimPrefix(p, root+"/"))
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	zh, en := files("skills_embed", "skills_embed/en"), files("skills_embed/en", "")
	if !slices.Equal(zh, en) {
		t.Fatalf("English platform assets differ from Chinese:\nzh %v\nen %v", zh, en)
	}
	for _, rel := range en {
		b, err := skillAssets.ReadFile("skills_embed/en/" + rel)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range string(b) {
			if unicode.Is(unicode.Han, r) {
				t.Errorf("skills_embed/en/%s contains Chinese", rel)
				break
			}
		}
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
