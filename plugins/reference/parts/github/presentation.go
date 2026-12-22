package github

import (
	hostingapi "github.com/cocofhu/grasp/internal/codehosting/api"
	"github.com/cocofhu/grasp/internal/conversationwire"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/prompts"
)

type GitHubPresentation struct {
	Label      string
	Commands   prompts.Key
	Hint       prompts.Key
	Discussion bool
}

var githubPresentations = map[conversationwire.ReferenceKind]GitHubPresentation{
	conversationwire.IssueReference: {
		Label: "issue", Commands: prompts.ReferenceGitHubIssueCommands, Hint: prompts.ReferenceGitHubHint,
	},
	conversationwire.PullReference: {
		Label: "PR", Commands: prompts.ReferenceGitHubPRCommands, Hint: prompts.ReferenceGitHubHint,
	},
	conversationwire.DiscussionReference: {
		Label: "Discussion", Hint: prompts.ReferenceGitHubDiscussionHint, Discussion: true,
	},
}

func GitHubPresentationFor(kind conversationwire.ReferenceKind) GitHubPresentation {
	if presentation, ok := githubPresentations[kind]; ok {
		return presentation
	}
	return githubPresentations[conversationwire.IssueReference]
}

// GitHubCommands renders the existing retrieval commands for a pinned GitHub reference.
func GitHubCommands(l lang.Tag, ref conversationwire.Reference) string {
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
func GitHubHint(l lang.Tag, ref conversationwire.Reference) string {
	commands := prompts.Args{"Commands": GitHubCommands(l, ref)}
	return prompts.Text(l, GitHubPresentationFor(ref.Kind).Hint, commands)
}

func githubDiscussionCommand(t hostingapi.GitHubTarget) string {
	return `python3 "${GRASP_RUNTIME_ROOT:-/opt/grasp-runtime}/current/scripts/read-github-discussion.py" ` + t.URL(conversationwire.DiscussionReference)
}
