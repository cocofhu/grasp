package github

import (
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/prompts"
	hostingapi "github.com/cocofhu/grasp/plugins/code-hosting/api"
	"github.com/cocofhu/grasp/plugins/code-hosting/api/gitref"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	referencemsg "github.com/cocofhu/grasp/plugins/reference/messages"
)

type GitHubPresentation struct {
	Label      string
	Commands   prompts.Key
	Hint       prompts.Key
	Discussion bool
}

var githubPresentations = map[chatref.ReferenceKind]GitHubPresentation{
	chatref.ReferenceKindGitHubIssue: {
		Label: "issue", Commands: referencemsg.ReferenceGitHubIssueCommands, Hint: referencemsg.ReferenceGitHubHint,
	},
	chatref.ReferenceKindGitHubPR: {
		Label: "PR", Commands: referencemsg.ReferenceGitHubPRCommands, Hint: referencemsg.ReferenceGitHubHint,
	},
	chatref.ReferenceKindGitHubDiscussion: {
		Label: "Discussion", Hint: referencemsg.ReferenceGitHubDiscussionHint, Discussion: true,
	},
}

func GitHubPresentationFor(kind chatref.ReferenceKind) GitHubPresentation {
	if presentation, ok := githubPresentations[kind]; ok {
		return presentation
	}
	return githubPresentations[chatref.ReferenceKindGitHubIssue]
}

// GitHubCommands renders the existing retrieval commands for a pinned GitHub reference.
func GitHubCommands(l lang.Tag, ref chatref.Reference) string {
	t, ok := hostingapi.ParseGitHubTarget(ref.Target, nil)
	if !ok {
		return ""
	}
	repo := t.Owner + "/" + t.Repo
	presentation := GitHubPresentationFor(ref.Kind)
	if presentation.Discussion {
		return githubDiscussionCommand(t)
	}
	target := prompts.Args{"Number": t.Number, "Repo": repo}
	return prompts.Text(l, presentation.Commands, target)
}

// GitHubHint tells the caller how to read a GitHub reference through its own tools.
func GitHubHint(l lang.Tag, ref chatref.Reference) string {
	commands := prompts.Args{"Commands": GitHubCommands(l, ref)}
	return prompts.Text(l, GitHubPresentationFor(ref.Kind).Hint, commands)
}

func githubDiscussionCommand(t hostingapi.GitHubTarget) string {
	return `python3 "${GRASP_RUNTIME_ROOT:-/opt/grasp-runtime}/current/scripts/read-github-discussion.py" ` + t.URL(gitref.ReferenceKindGitHubDiscussion)
}
