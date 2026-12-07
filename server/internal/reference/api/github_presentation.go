package api

import (
	"github.com/cocofhu/grasp/internal/conversationwire"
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
