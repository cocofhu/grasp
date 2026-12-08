package services

import (
	hostingapi "github.com/cocofhu/grasp/internal/codehosting/api"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	refapi "github.com/cocofhu/grasp/internal/reference/api"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
)

func TestPickGitHubToken(t *testing.T) {
	creds := []sandbox.GitCredential{
		{Kind: "ssh", Scope: "github.com", Secret: "ssh"},
		{Kind: sandbox.RepoCredentialGitHubHTTPS, Scope: "https://gitlab.com", Secret: "gitlab"},
		{Kind: sandbox.RepoCredentialGitHubHTTPS, Scope: "", Secret: "host"},
		{Kind: sandbox.RepoCredentialGitHubHTTPS, Scope: "github.com", Secret: "host2"},
		{Kind: sandbox.RepoCredentialGitHubHTTPS, Scope: "https://github.com/acme/web.git", Secret: "repo"},
		{Kind: sandbox.RepoCredentialGitHubHTTPS, Scope: "://bad", Secret: "bad"},
	}
	if got := hostingapi.PickGitHubToken(creds, "ACME", "Web"); got != "repo" {
		t.Fatalf("repo scope: %q", got)
	}
	if got := hostingapi.PickGitHubToken(creds, "acme", "api"); got != "host" {
		t.Fatalf("host scope: %q", got)
	}
	if got := hostingapi.PickGitHubToken(nil, "a", "b"); got != "" {
		t.Fatalf("anonymous: %q", got)
	}
}

func TestGitHubReferencePromptText(t *testing.T) {
	pr := models.MessageReference{Kind: models.ReferenceKindGitHubPR, Target: "acme/web#7", Title: "Fix", URL: "u"}
	if got := renderGitHubReference(lang.ZH, pr); !strings.Contains(got, "gh pr view 7 -R acme/web") || !strings.Contains(got, "「Fix」") {
		t.Fatalf("pr: %s", got)
	}
	issue := models.MessageReference{Kind: models.ReferenceKindGitHubIssue, Target: "acme/web#3", Access: models.ReferenceAccessDenied, Error: "GitHub 404"}
	if got := renderGitHubReference(lang.ZH, issue); !strings.Contains(got, "访问失败") || !strings.Contains(got, "GitHub 404") {
		t.Fatalf("denied: %s", got)
	}
	if got := refapi.GitHubHint(lang.ZH, issue); !strings.Contains(got, "gh issue view 3 -R acme/web") {
		t.Fatalf("hint: %s", got)
	}
	discussion := models.MessageReference{Kind: models.ReferenceKindGitHubDiscussion, Target: "acme/web#3", Access: models.ReferenceAccessDenied}
	if got := renderGitHubReference(lang.ZH, discussion); !strings.Contains(got, "访问失败") || !strings.Contains(got, `read-github-discussion.py" https://github.com/acme/web/discussions/3`) {
		t.Fatalf("discussion with insufficient API permissions: %s", got)
	}
	if refapi.GitHubCommands(lang.ZH, models.MessageReference{Target: "junk"}) != "" {
		t.Fatal("junk target")
	}
}
