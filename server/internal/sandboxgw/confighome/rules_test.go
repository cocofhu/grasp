package confighome

import (
	"io/fs"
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
