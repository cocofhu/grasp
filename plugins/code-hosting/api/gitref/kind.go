// Package gitref defines code-host item kinds and repository coordinates.
package gitref

// ReferenceKind identifies a code host item.
//
//grasp:enum
type ReferenceKind string

const (
	ReferenceKindUnset            ReferenceKind = ""
	ReferenceKindGitHubIssue      ReferenceKind = "github_issue"
	ReferenceKindGitHubPR         ReferenceKind = "github_pr"
	ReferenceKindGitHubDiscussion ReferenceKind = "github_discussion"
)
