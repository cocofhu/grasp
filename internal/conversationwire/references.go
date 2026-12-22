package conversationwire

import (
	"time"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
)

// Reference and Repository are embedded values in messages and run attributes.
type Reference = models.MessageReference
type Repository = reporef.SessionRepo
type ReferenceKind = models.ReferenceKind
type ReferenceState = models.ReferenceState
type SearchLane = models.ReferenceSearchLane

const (
	ConversationReference = models.ReferenceKindConversation
	IssueReference        = models.ReferenceKindGitHubIssue
	PullReference         = models.ReferenceKindGitHubPR
	DiscussionReference   = models.ReferenceKindGitHubDiscussion
	ArtifactReference     = models.ReferenceKindArtifact
	UnsetReference        = models.ReferenceKindUnset

	ConversationLane = models.ReferenceSearchLaneConversation
	GitHubLane       = models.ReferenceSearchLaneGitHub
	DiscussionLane   = models.ReferenceSearchLaneDiscussion
	ArtifactLane     = models.ReferenceSearchLaneArtifact

	ReferenceErrorDeleted = models.ReferenceErrorDeleted

	ReferenceAccessOK        = models.ReferenceAccessOK
	ReferenceAccessDenied    = models.ReferenceAccessDenied
	ReferenceAccessUnchecked = models.ReferenceAccessUnchecked
)

// ConversationCandidate is a Conversation offered in the @ reference picker. It never
// carries message text.
type ConversationCandidate struct {
	Kind         ReferenceKind `json:"kind"`
	Target       string        `json:"target"`
	Title        string        `json:"title"`
	Status       string        `json:"status"`
	LastActiveAt *time.Time    `json:"lastActiveAt,omitempty"`
}

// ReferenceHintError answers a read_reference call for a reference the Agent
// reads itself (GitHub): the hint carries the commands to run instead.
type ReferenceHintError struct {
	Hint string
}

func (e *ReferenceHintError) Error() string { return e.Hint }

// GitHubError classifies failures from resolving a GitHub reference.
//
//grasp:enum
type GitHubError string

const (
	GitHubNotFound     GitHubError = "not_found"
	GitHubUnauthorized GitHubError = "unauthorized"
	GitHubForbidden    GitHubError = "forbidden"
	GitHubRateLimited  GitHubError = "rate_limited"
	GitHubTimeout      GitHubError = "timeout"
	GitHubUpstream     GitHubError = "upstream"
	GitHubInvalid      GitHubError = "invalid"
	GitHubNoError      GitHubError = ""
)

// ReferenceHint identifies guidance returned with a reference search result.
//
//grasp:enum
type ReferenceHint string

const (
	NoRepository         ReferenceHint = "no_repo"
	QueryTooShort        ReferenceHint = "query_too_short"
	DiscussionCredential ReferenceHint = "discussion_credential"
	DiscussionNoRepo     ReferenceHint = "discussion_no_repo"
	NoHint               ReferenceHint = ""
)

type GitHubRateLimit struct {
	Remaining int       `json:"remaining"`
	ResetAt   time.Time `json:"resetAt"`
}

// GitHubCounts holds the available counts for both kinds in the GitHub lane.
type GitHubCounts struct {
	Issue *int `json:"issue,omitempty"`
	PR    *int `json:"pr,omitempty"`
}

// SearchError carries the error for one picker lane even when HTTP succeeds.
type SearchError struct {
	Code         apperr.Code    `json:"code"`
	Message      string         `json:"message"`
	Params       map[string]any `json:"params,omitempty"`
	Reason       GitHubError    `json:"reason"`
	RetryAfterMs int64          `json:"retryAfterMs,omitempty"`
}

// SearchResult holds one lane. Items carries the slice of candidates for Lane.
type SearchResult struct {
	Lane       string           `json:"lane"`
	Items      any              `json:"items"`
	Total      *int             `json:"total,omitempty"`
	NextPage   int              `json:"nextPage,omitempty"`
	Incomplete bool             `json:"incomplete,omitempty"`
	Source     string           `json:"source,omitempty"`
	Hint       ReferenceHint    `json:"hint,omitempty"`
	RateLimit  *GitHubRateLimit `json:"rateLimit,omitempty"`
	Counts     *GitHubCounts    `json:"counts,omitempty"`
	Error      *SearchError     `json:"error,omitempty"`
}

// ReferenceSearchSource describes how the results of a reference search were obtained.
//
//grasp:enum
type ReferenceSearchSource string

const (
	ReferenceSearchSourceSearch ReferenceSearchSource = "search"
	ReferenceSearchSourceNone   ReferenceSearchSource = "none"
	ReferenceSearchSourceExact  ReferenceSearchSource = "exact"
	ReferenceSearchSourceRecent ReferenceSearchSource = "recent"
)
