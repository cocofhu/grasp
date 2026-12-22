package i18nguard

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/buildmanifest"
)

const commentAllowlistPath = "comment_allowlist.json"

func TestNoChineseComments(t *testing.T) {
	data, err := os.ReadFile(commentAllowlistPath)
	if err != nil {
		t.Fatal(err)
	}
	var allowed map[string]string
	if err := json.Unmarshal(data, &allowed); err != nil {
		t.Fatal(err)
	}

	repository := filepath.Join("..", "..")
	dirs, err := buildmanifest.ServerPluginDirs(repository)
	if err != nil {
		t.Fatal(err)
	}
	dirs = append(dirs, "internal", "cmd", "kernel", "server", "sandbox-gateway/gateway", "sandbox-gateway/sandbox")
	comments := map[string][]token.Position{}
	for _, dir := range dirs {
		if err := collectChineseComments(repository, dir, comments); err != nil {
			t.Fatal(err)
		}
	}
	for _, issue := range commentAllowlistIssues(comments, allowed) {
		t.Error(issue)
	}
}

// collectChineseComments scans comments in Go source and tests. Embedded
// product text and fixture directories follow the repository's i18n boundary.
func collectChineseComments(repository, dir string, comments map[string][]token.Position) error {
	fset := token.NewFileSet()
	return filepath.WalkDir(filepath.Join(repository, dir), func(filename string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			switch entry.Name() {
			case "testdata", "prompts", "locales", "vendor", "node_modules":
				return filepath.SkipDir
			}
			if strings.HasPrefix(entry.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(filename, ".go") {
			return nil
		}
		file, err := parser.ParseFile(fset, filename, nil, parser.ParseComments|parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(repository, filename)
		if err != nil {
			return err
		}
		for _, group := range file.Comments {
			for _, comment := range group.List {
				if strings.ContainsFunc(comment.Text, isHan) {
					digest := sha256.Sum256([]byte(comment.Text))
					key := fmt.Sprintf("%s#%x", filepath.ToSlash(relative), digest)
					comments[key] = append(comments[key], fset.Position(comment.Pos()))
				}
			}
		}
		return nil
	})
}

func commentAllowlistIssues(comments map[string][]token.Position, allowed map[string]string) []string {
	var issues []string
	for _, key := range slices.Sorted(maps.Keys(comments)) {
		positions := comments[key]
		if _, exists := allowed[key]; !exists {
			issues = append(issues, fmt.Sprintf(
				"%s: use English in Go comments (%s has %d occurrence(s))", positions[0], key, len(positions)))
		}
	}
	for _, key := range slices.Sorted(maps.Keys(allowed)) {
		n, reason, found := strings.Cut(allowed[key], ":")
		limit, err := strconv.Atoi(n)
		if !found || err != nil || limit < 1 || strings.TrimSpace(reason) == "" {
			issues = append(issues, fmt.Sprintf("%s: comment allowlist entries need a positive count and a reason", key))
			continue
		}
		positions := comments[key]
		switch {
		case len(positions) > limit:
			issues = append(issues, fmt.Sprintf(
				"%s: comment exception %s allows %d occurrence(s), found %d", positions[limit], key, limit, len(positions)))
		case len(positions) < limit:
			issues = append(issues, fmt.Sprintf(
				"%s: comment allowlist counts %d occurrence(s), found %d; remove the stale occurrences", key, limit, len(positions)))
		}
	}
	return issues
}
