package reference

import (
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/conversationwire"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/reference/api"
)

func TestGitHubReferencePromptText(t *testing.T) {
	pr := conversationwire.Reference{Kind: conversationwire.PullReference, Target: "acme/web#7", Title: "Fix", URL: "u"}
	if got := renderGitHubReference(lang.ZH, pr); !strings.Contains(got, "gh pr view 7 -R acme/web") || !strings.Contains(got, "「Fix」") {
		t.Fatalf("pr: %s", got)
	}
	issue := conversationwire.Reference{Kind: conversationwire.IssueReference, Target: "acme/web#3", Access: conversationwire.ReferenceAccessDenied, Error: "GitHub 404"}
	if got := renderGitHubReference(lang.ZH, issue); !strings.Contains(got, "访问失败") || !strings.Contains(got, "GitHub 404") {
		t.Fatalf("denied: %s", got)
	}
	if got := api.GitHubHint(lang.ZH, issue); !strings.Contains(got, "gh issue view 3 -R acme/web") {
		t.Fatalf("hint: %s", got)
	}
	discussion := conversationwire.Reference{Kind: conversationwire.DiscussionReference, Target: "acme/web#3", Access: conversationwire.ReferenceAccessDenied}
	if got := renderGitHubReference(lang.ZH, discussion); !strings.Contains(got, "访问失败") || !strings.Contains(got, `read-github-discussion.py" https://github.com/acme/web/discussions/3`) {
		t.Fatalf("discussion with insufficient API permissions: %s", got)
	}
	if api.GitHubCommands(lang.ZH, conversationwire.Reference{Target: "junk"}) != "" {
		t.Fatal("junk target")
	}
}
