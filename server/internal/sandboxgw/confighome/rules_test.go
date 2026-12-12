package confighome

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

func TestWorkflowHistoryRuleStripsOnlyForSolo(t *testing.T) {
	for _, l := range []lang.Tag{lang.ZH, lang.EN} {
		rule, err := skillAssets.ReadFile(embeddedRoot(l) + "/rules/grasp-tool.md")
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(rule), workflowHistoryRules[l]) {
			t.Fatalf("%s grasp-tool.md no longer contains the workflow history sentence; update workflowHistoryRules", l)
		}
		for _, omit := range []bool{false, true} {
			dir, err := Build(t.TempDir(), ConfigHomeSpec{Language: l, IncludeGraspTool: true, OmitWorkflowHistoryRule: omit})
			if err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(filepath.Join(dir, "rules", "grasp-tool.md"))
			if err != nil {
				t.Fatal(err)
			}
			mentioned := strings.Contains(string(got), "list_run_history") || strings.Contains(string(got), "get_history_detail")
			if mentioned == omit {
				t.Fatalf("%s omit=%v: workflow history tools mentioned=%v", l, omit, mentioned)
			}
			if omit && !strings.Contains(string(got), "get_history") {
				t.Fatalf("%s Solo history guidance lost:\n%s", l, got)
			}
			for _, line := range strings.Split(string(got), "\n") {
				if strings.HasSuffix(line, " ") && !strings.Contains(string(rule), line+"\n") {
					t.Fatalf("%s omit=%v left a trailing space: %q", l, omit, line)
				}
			}
		}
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
