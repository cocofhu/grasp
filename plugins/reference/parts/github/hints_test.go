package github

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/cocofhu/grasp/internal/conversationwire"
	"github.com/cocofhu/grasp/internal/lang"
)

func TestGitHubHintText(t *testing.T) {
	for _, l := range lang.Supported {
		issue := conversationwire.Reference{Kind: conversationwire.IssueReference, Target: "acme/web#7", URL: "https://github.com/acme/web/issues/7"}
		discussion := conversationwire.Reference{Kind: conversationwire.DiscussionReference, Target: "acme/web#9"}
		got := GitHubHint(l, issue) + "\n---\n" + GitHubHint(l, discussion)
		want, err := os.ReadFile(filepath.Join("testdata", string(l), "reference_hints.txt"))
		if err != nil || got != string(want) {
			t.Errorf("%s: unexpected GitHub hints %q (%v)", l, got, err)
		}
	}
}
