package gitref

import "time"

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
