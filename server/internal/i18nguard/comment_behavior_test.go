package i18nguard

import (
	"go/token"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestCollectChineseCommentsIncludesTestsAndExcludesProductFixtures(t *testing.T) {
	root := t.TempDir()
	code := "package sample\n\n// \u4e2d\nvar value = \"\u4e2d\"\nvar block = 1 /* \u4e2d */\n"
	files := map[string]string{
		"server/source.go":                     code,
		"server/source_test.go":                "package sample\n// \u4e2d\n",
		"server/testdata/source.go":            code,
		"server/internal/prompts/source.go":    code,
		"server/internal/locales/source.go":    code,
		"server/internal/team_embed/source.go": code,
		"server/internal/vendor/source.go":     code,
		"server/.hidden/source.go":             code,
		"server/internal/node_modules/code.go": code,
	}
	for filename, content := range files {
		filename = filepath.Join(root, filename)
		if err := os.MkdirAll(filepath.Dir(filename), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filename, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}

	found := map[string][]token.Position{}
	if err := collectChineseComments(root, "server", found); err != nil {
		t.Fatal(err)
	}
	var sourceFiles []string
	for _, key := range slices.Sorted(maps.Keys(found)) {
		filename, _, _ := strings.Cut(key, "#")
		sourceFiles = append(sourceFiles, filename)
		if len(found[key]) != 1 {
			t.Fatalf("%s must have one comment", key)
		}
	}
	want := []string{"server/source.go", "server/source.go", "server/source_test.go"}
	if !slices.Equal(sourceFiles, want) {
		t.Fatalf("found comments in %v, want %v", sourceFiles, want)
	}
}

func TestCommentAllowlistRequiresExactOccurrences(t *testing.T) {
	position := token.Position{Filename: "server/source.go", Line: 3, Column: 1}
	current := "server/source.go#current"
	different := "server/source.go#different"
	for _, test := range []struct {
		name     string
		approved map[string]string
		found    map[string][]token.Position
		error    string
	}{
		{
			name: "existing comment", approved: map[string]string{current: "1: Existing comment."},
			found: map[string][]token.Position{current: {position}},
		},
		{
			name: "same file with a new comment", approved: map[string]string{current: "1: Existing comment."},
			found: map[string][]token.Position{current: {position}, different: {position}}, error: "use English",
		},
		{
			name: "duplicate comment", approved: map[string]string{current: "1: Existing comment."},
			found: map[string][]token.Position{current: {position, position}}, error: "found 2",
		},
		{
			name: "translated comment", approved: map[string]string{current: "1: Existing comment."}, error: "remove the stale",
		},
		{
			name: "missing count", approved: map[string]string{current: "Existing comment."},
			found: map[string][]token.Position{current: {position}}, error: "positive count",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			issues := commentAllowlistIssues(test.found, test.approved)
			if test.error == "" {
				if len(issues) != 0 {
					t.Fatalf("expected no issues, got %v", issues)
				}
				return
			}
			if len(issues) != 1 || !strings.Contains(issues[0], test.error) {
				t.Fatalf("expected %q issue, got %v", test.error, issues)
			}
		})
	}
}
