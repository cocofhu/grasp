package chatref

import "github.com/cocofhu/grasp/plugins/code-hosting/api/gitref"

// ReferenceKind identifies the target of a MessageReference.
//
//grasp:enum
type ReferenceKind string

const (
	ReferenceKindUnset            ReferenceKind = ""
	ReferenceKindConversation     ReferenceKind = "conversation"
	ReferenceKindGitHubIssue      ReferenceKind = ReferenceKind(gitref.ReferenceKindGitHubIssue)
	ReferenceKindGitHubPR         ReferenceKind = ReferenceKind(gitref.ReferenceKindGitHubPR)
	ReferenceKindGitHubDiscussion ReferenceKind = ReferenceKind(gitref.ReferenceKindGitHubDiscussion)
	ReferenceKindArtifact         ReferenceKind = "artifact"
)

// ReferenceAccess records the access check in MessageReference.Access.
//
//grasp:enum
type ReferenceAccess string

const (
	ReferenceAccessUnset     ReferenceAccess = ""
	ReferenceAccessOK        ReferenceAccess = "ok"
	ReferenceAccessDenied    ReferenceAccess = "denied"
	ReferenceAccessUnchecked ReferenceAccess = "unchecked"
)
