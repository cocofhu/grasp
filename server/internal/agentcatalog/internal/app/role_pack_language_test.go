package app

import (
	"errors"
	"io/fs"
	"path"
	"slices"
	"strings"
	"testing"
	"unicode"

	"github.com/cocofhu/grasp/internal/lang"
)

func hasHan(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool { return unicode.Is(unicode.Han, r) }) >= 0
}

// Every role pack has an English workspace with the same files, in English.
func TestRolePacksHaveEnglishWorkspaces(t *testing.T) {
	for _, role := range TeamEngineerTemplates {
		names := func(l lang.Tag) []string {
			var out []string
			root := path.Join(teamEmbedRoot, role.EmbedName, templateWorkDir(l))
			if err := fs.WalkDir(teamEmbedFS, root, func(p string, d fs.DirEntry, err error) error {
				if err == nil && !d.IsDir() {
					out = append(out, strings.TrimPrefix(p, root+"/"))
				}
				return err
			}); err != nil {
				t.Fatal(err)
			}
			return out
		}
		if zh, en := names(lang.ZH), names(lang.EN); !slices.Equal(zh, en) {
			t.Errorf("%s: English workspace files %v differ from Chinese %v", role.EmbedName, en, zh)
		}
		tmpl, err := (builtins{}).LoadTeamAgentTemplate(role.EmbedName, lang.EN)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range tmpl.Files {
			if hasHan(f.Content) {
				t.Errorf("%s/%s: English role pack contains Chinese", role.EmbedName, f.Path)
			}
		}
	}
}

// A new Agent gets the role pack in its own language; without one it keeps
// the Chinese pack it always had.
func TestApplyCreateTemplateFollowsAgentLanguage(t *testing.T) {
	agentsMD := func(a Agent) string {
		for _, f := range a.Files {
			if f.Path == "AGENTS.md" {
				return f.Content
			}
		}
		t.Fatal("no AGENTS.md")
		return ""
	}
	en := Agent{Language: string(lang.EN)}
	if err := (builtins{}).ApplyCreateTemplate("clarify", &en); err != nil {
		t.Fatal(err)
	}
	if md := agentsMD(en); hasHan(md) || !strings.HasPrefix(md, "# Requirement clarification") {
		t.Fatalf("English Agent got a non-English pack:\n%s", md)
	}
	for _, l := range []string{"", string(lang.ZH)} {
		zh := Agent{Language: l}
		if err := (builtins{}).ApplyCreateTemplate("clarify", &zh); err != nil {
			t.Fatal(err)
		}
		if md := agentsMD(zh); !strings.HasPrefix(md, "# 需求澄清") {
			t.Fatalf("language %q: Chinese pack changed:\n%s", l, md)
		}
	}
	if err := (builtins{}).ApplyCreateTemplate("clarify", &Agent{Language: "fr"}); !errors.Is(err, ErrInvalidAgentLanguage) {
		t.Fatalf("unsupported language: err = %v, want ErrInvalidAgentLanguage", err)
	}
}
