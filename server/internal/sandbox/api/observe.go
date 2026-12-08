package api

import (
	"context"
	"errors"
)

// ErrSandboxAbsent identifies a missing node record or a stopped workload.
var ErrSandboxAbsent = errors.New("not found")

// RunNodeRecord keeps the original selected row available for projection.
type RunNodeRecord struct {
	Name         string
	Provisioning bool
	View         func(context.Context) View
}

// NodeLogRecord resolves a live log or the original archive fallback.
type NodeLogRecord struct {
	Name        string
	HasWorkload bool
	Archive     func() (string, error)
}

// RunNodeAbsent reports that a node has no active sandbox.
type RunNodeAbsent struct {
	Found bool `json:"found"`
}
