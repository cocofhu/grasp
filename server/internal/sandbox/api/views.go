package api

import "time"

// View carries the public sandbox record and its current gateway observation.
type View struct {
	ID                uint              `json:"id"`
	Name              string            `json:"name"`
	Profile           string            `json:"profile"`
	Purpose           string            `json:"purpose"`
	Status            string            `json:"status"`
	RepoURL           string            `json:"repoUrl,omitempty"`
	RunID             string            `json:"runId,omitempty"`
	WorkflowID        string            `json:"workflowId,omitempty"`
	WorkflowName      string            `json:"workflowName,omitempty"`
	NodeID            string            `json:"nodeId,omitempty"`
	ThreadID          string            `json:"threadId,omitempty"`
	Shared            bool              `json:"shared,omitempty"`
	Error             string            `json:"error,omitempty"`
	LastActiveAt      *time.Time        `json:"lastActiveAt,omitempty"`
	ModelActiveAt     *time.Time        `json:"modelActiveAt,omitempty"`
	RecoveryKind      string            `json:"recoveryKind,omitempty"`
	CleanupPending    bool              `json:"cleanupPending,omitempty"`
	DestroyAt         *time.Time        `json:"destroyAt,omitempty"`
	CreatedAt         time.Time         `json:"createdAt"`
	UpdatedAt         time.Time         `json:"updatedAt"`
	ContainerStatus   string            `json:"containerStatus"`
	Busy              bool              `json:"busy"`
	Connected         bool              `json:"connected"`
	HasCodeServer     bool              `json:"hasCodeServer"`
	HasACP            bool              `json:"hasAcp"`
	Password          string            `json:"password,omitempty"`
	Endpoints         map[string]string `json:"endpoints,omitempty"`
	EndpointTransport string            `json:"endpointTransport,omitempty"`
}

// Capacity reports the shared admission count and configured limit.
type Capacity struct {
	Used  int `json:"used"`
	Limit int `json:"limit"`
}

// LogView describes an available sandbox log.
type LogView struct {
	Content string `json:"content"`
	Live    bool   `json:"live"`
	Found   bool   `json:"found"`
}

// StopResult reports the recorded status after a request to stop a sandbox.
type StopResult struct {
	Status string `json:"status"`
}

// CleanupResult reports stops and skips from a bulk cleanup request.
type CleanupResult struct {
	Destroyed int `json:"destroyed"`
	Skipped   int `json:"skipped"`
}
