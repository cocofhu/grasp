package github

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
)

func TestGitHubHintText(t *testing.T) {
	for _, l := range lang.Supported {
		issue := chatref.Reference{Kind: chatref.ReferenceKindGitHubIssue, Target: "acme/web#7", URL: "https://github.com/acme/web/issues/7"}
		discussion := chatref.Reference{Kind: chatref.ReferenceKindGitHubDiscussion, Target: "acme/web#9"}
		got := GitHubHint(l, issue) + "\n---\n" + GitHubHint(l, discussion)
		want, err := os.ReadFile(filepath.Join("testdata", string(l), "reference_hints.txt"))
		if err != nil || got != string(want) {
			t.Errorf("%s: unexpected GitHub hints %q (%v)", l, got, err)
		}
	}
}
