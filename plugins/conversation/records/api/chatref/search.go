// Package chatref defines pinned message references and the optional search and read interfaces.
package chatref

import (
	"time"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/plugins/code-hosting/api/gitref"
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

// SearchError carries the error for one picker lane even when HTTP succeeds.
type SearchError struct {
	Code         apperr.Code        `json:"code"`
	Message      string             `json:"message"`
	Params       map[string]any     `json:"params,omitempty"`
	Reason       gitref.GitHubError `json:"reason"`
	RetryAfterMs int64              `json:"retryAfterMs,omitempty"`
}

// SearchResult holds one lane. Items carries the slice of candidates for Lane.
type SearchResult struct {
	Lane       string                  `json:"lane"`
	Items      any                     `json:"items"`
	Total      *int                    `json:"total,omitempty"`
	NextPage   int                     `json:"nextPage,omitempty"`
	Incomplete bool                    `json:"incomplete,omitempty"`
	Source     string                  `json:"source,omitempty"`
	Hint       gitref.ReferenceHint    `json:"hint,omitempty"`
	RateLimit  *gitref.GitHubRateLimit `json:"rateLimit,omitempty"`
	Counts     *gitref.GitHubCounts    `json:"counts,omitempty"`
	Error      *SearchError            `json:"error,omitempty"`
}
