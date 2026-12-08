// Package api contains the notification service contract.
package api

import "errors"

const DefaultPageSize = 20

var (
	ErrUsernameRequired = errors.New("username required")
	ErrRunIDRequired    = errors.New("runId required")
)

// Service reads terminal-run notifications and records per-user reads.
type Service interface {
	ListPage(username, filter string, page, pageSize int) (Page, error)
	MarkRead(username, runID string) error
	MarkAllRead(username string) error
}

// Item is one inbox row. Unread is computed server-side; no id array.
type Item struct {
	RunID          string `json:"runId"`
	Status         string `json:"status"`
	Title          string `json:"title"`
	TitleNeutral   bool   `json:"titleNeutral"`
	WorkflowName   string `json:"workflowName"`
	StartedAt      string `json:"startedAt"`
	FinishedApprox string `json:"finishedApprox"`
	Unread         bool   `json:"unread"`
	BeforeBaseline bool   `json:"beforeBaseline"`
}

// Page is a paginated inbox slice plus global counts.
type Page struct {
	Items       []Item `json:"items"`
	Page        int    `json:"page"`
	PageSize    int    `json:"pageSize"`
	Total       int64  `json:"total"`
	AllCount    int64  `json:"allCount"`
	UnreadCount int64  `json:"unreadCount"`
	ReadCount   int64  `json:"readCount"`
}
