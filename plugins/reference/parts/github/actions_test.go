package github

import (
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
)

func TestGitHubReferencePromptText(t *testing.T) {
	pr := chatref.Reference{Kind: chatref.ReferenceKindGitHubPR, Target: "acme/web#7", Title: "Fix", URL: "u"}
	if got := renderGitHubReference(lang.ZH, pr); !strings.Contains(got, "gh pr view 7 -R acme/web") || !strings.Contains(got, "「Fix」") {
		t.Fatalf("pr: %s", got)
	}
	issue := chatref.Reference{Kind: chatref.ReferenceKindGitHubIssue, Target: "acme/web#3", Access: chatref.ReferenceAccessDenied, Error: "GitHub 404"}
	if got := renderGitHubReference(lang.ZH, issue); !strings.Contains(got, "访问失败") || !strings.Contains(got, "GitHub 404") {
		t.Fatalf("denied: %s", got)
	}
	if got := GitHubHint(lang.ZH, issue); !strings.Contains(got, "gh issue view 3 -R acme/web") {
		t.Fatalf("hint: %s", got)
	}
	discussion := chatref.Reference{Kind: chatref.ReferenceKindGitHubDiscussion, Target: "acme/web#3", Access: chatref.ReferenceAccessDenied}
	if got := renderGitHubReference(lang.ZH, discussion); !strings.Contains(got, "访问失败") || !strings.Contains(got, `read-github-discussion.py" https://github.com/acme/web/discussions/3`) {
		t.Fatalf("discussion with insufficient API permissions: %s", got)
	}
	if GitHubCommands(lang.ZH, chatref.Reference{Target: "junk"}) != "" {
		t.Fatal("junk target")
	}
}
