package models

import "github.com/cocofhu/grasp/internal/sessionstate"

type ConversationStatus = sessionstate.Status

const (
	ConversationStatusStarting = sessionstate.Starting
	ConversationStatusRunning  = sessionstate.Running
	ConversationStatusClosed   = sessionstate.Closed
	ConversationStatusError    = sessionstate.Error
	ConversationStatusClosing  = sessionstate.Closing
)

// ConversationMessageStatus records a turn result or a system command in ConversationMessage.Status.
//
//grasp:enum
type ConversationMessageStatus string

const (
	ConversationMessageStatusUnset          ConversationMessageStatus = ""
	ConversationMessageStatusOK             ConversationMessageStatus = "ok"
	ConversationMessageStatusFailed         ConversationMessageStatus = "failed"
	ConversationMessageStatusStopped        ConversationMessageStatus = "stopped"
	ConversationMessageStatusContextNew     ConversationMessageStatus = "context_new"
	ConversationMessageStatusContextCompact ConversationMessageStatus = "context_compact"
)

// ConversationMessageRole is the speaker in ConversationMessage.Role.
//
//grasp:enum
type ConversationMessageRole string

const (
	ConversationMessageRoleUser      ConversationMessageRole = "user"
	ConversationMessageRoleAssistant ConversationMessageRole = "assistant"
	ConversationMessageRoleSystem    ConversationMessageRole = "system"
)

// ReferenceKind identifies the target of a MessageReference.
//
//grasp:enum
type ReferenceKind string

const (
	ReferenceKindUnset            ReferenceKind = ""
	ReferenceKindConversation     ReferenceKind = "conversation"
	ReferenceKindGitHubIssue      ReferenceKind = "github_issue"
	ReferenceKindGitHubPR         ReferenceKind = "github_pr"
	ReferenceKindGitHubDiscussion ReferenceKind = "github_discussion"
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

// ReferenceState records the external GitHub state in MessageReference.State.
//
//grasp:enum
type ReferenceState string

const (
	ReferenceStateUnset  ReferenceState = ""
	ReferenceStateOpen   ReferenceState = "open"
	ReferenceStateClosed ReferenceState = "closed"
	ReferenceStateMerged ReferenceState = "merged"
)
