package api

import "time"

// WorktreeSetupState describes a single repository's initialization attempt.
//
//grasp:enum
type WorktreeSetupState string

const (
	SetupQueued    WorktreeSetupState = "queued"
	SetupRunning   WorktreeSetupState = "running"
	SetupSucceeded WorktreeSetupState = "succeeded"
	SetupFailed    WorktreeSetupState = "failed"
)

// Setup is deliberately separate from Git readiness. Only a folder owner
// sees the bounded log; it never becomes an agent prompt.
type Setup struct {
	State     WorktreeSetupState `json:"state"`
	StartedAt time.Time          `json:"startedAt"`
	Log       string             `json:"log,omitempty"`
	Copied    int                `json:"copied,omitempty"`
}

// SetupInput identifies a single repository in the host-owned folder catalog.
type SetupInput struct {
	ProjectID string `json:"projectId"`
}

// SetupConfig is writable only via the authenticated folder settings API.
// MCP tools cannot supply shell commands as part of a checkout.
type SetupConfig struct {
	ProjectID string  `json:"projectId"`
	Script    *string `json:"script"`
}
