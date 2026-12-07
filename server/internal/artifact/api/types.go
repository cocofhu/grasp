package api

import (
	"io"
	"time"
)

// Filter scopes a catalog query. Session selects artifacts without a workflow.
type Filter struct {
	WorkflowID string
	Session    bool
	Q          string
}

// Artifact describes the live revision of a stored artifact.
type Artifact struct {
	ID           string    `json:"id"`
	RunID        string    `json:"runId"`
	NodeID       string    `json:"nodeId"`
	WorkflowID   string    `json:"workflowId"`
	WorkflowName string    `json:"workflowName"`
	Name         string    `json:"name"`
	Kind         string    `json:"kind"`
	SizeBytes    int       `json:"sizeBytes"`
	Content      string    `json:"-"`
	MimeType     string    `json:"mimeType,omitempty"`
	SHA256       string    `json:"sha256,omitempty"`
	SessionID    string    `json:"sessionId,omitempty"`
	PrivateFile  bool      `json:"-"`
	PathRef      string    `json:"-"`
	CreatedAt    time.Time `json:"createdAt"`
	UpdatedAt    time.Time `json:"updatedAt"`
	Revision     int       `json:"revision"`
	RunTitle     string    `json:"runTitle,omitempty"`
}

// Version describes a superseded revision of a stored artifact.
type Version struct {
	ID         uint      `json:"-"`
	ArtifactID string    `json:"artifactId"`
	RunID      string    `json:"runId"`
	NodeID     string    `json:"nodeId"`
	Revision   int       `json:"revision"`
	Kind       string    `json:"kind"`
	SizeBytes  int       `json:"sizeBytes"`
	Content    string    `json:"-"`
	MimeType   string    `json:"mimeType,omitempty"`
	SHA256     string    `json:"sha256,omitempty"`
	PathRef    string    `json:"-"`
	CreatedAt  time.Time `json:"createdAt"`
}

// Tree reports catalog counts by workflow and for session artifacts.
type Tree struct {
	Count        int64          `json:"count"`
	Workflows    []TreeWorkflow `json:"workflows"`
	SessionCount int64          `json:"sessionCount"`
}

// TreeWorkflow counts the artifacts associated with one workflow.
type TreeWorkflow struct {
	WorkflowID   string `json:"workflowId"`
	WorkflowName string `json:"workflowName"`
	Count        int64  `json:"count"`
}

// Attachment identifies the exact artifact revision attached to a turn.
type Attachment struct {
	ArtifactID string `json:"artifactId"`
	Revision   int    `json:"revision"`
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	MimeType   string `json:"mimeType,omitempty"`
	SizeBytes  int    `json:"sizeBytes"`
	Caption    string `json:"caption,omitempty"`
}

// FileRef selects an artifact by ID. Revision zero selects the current revision.
type FileRef struct {
	ID       string
	Revision int
}

// File contains a stream and its metadata. The caller closes the stream.
type File struct {
	Artifact Artifact
	Reader   io.ReadSeekCloser
	MimeType string
	SHA256   string
}

// Stamp identifies the live revision of a named run artifact.
type Stamp struct {
	Name     string
	Node     string
	Revision int
}

// Info is a per-run artifact listing entry.
type Info struct {
	Name string `json:"name"`
	Node string `json:"node"`
	Size int    `json:"size"`
	Note string `json:"note,omitempty"`
}
