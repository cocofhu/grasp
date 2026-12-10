// Package sandboxops wires sandbox lifecycle use cases to their owners.
package sandboxops

import (
	"context"

	"github.com/cocofhu/grasp/internal/prompts"
	"github.com/cocofhu/grasp/internal/runtime"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	"github.com/cocofhu/grasp/internal/sandboxgw"
)

type runOperations interface {
	BeginRunRegistration(info sandboxapi.RunRegistration) error
	RegisterRunRegistration(info sandboxapi.RunRegistration)
	UnregisterRunSandbox(name string)
	RetireRunSandbox(name string)
	ParkRunSandbox(name string)
	AcquireRunSandbox(ctx context.Context, name string) (func(), error)
	ResumeRunSandbox(ctx context.Context, runID, nodeID string) (*sandboxgw.Sandbox, bool, bool, error)
	ArchiveRunSandboxLogs(ctx context.Context, runID string) (int, prompts.Key)
}

// RunRegistry exposes the Sandbox lifecycle capabilities to runtime providers.
type RunRegistry struct{ runOperations }

var (
	_ runtime.SandboxRegistry       = (*RunRegistry)(nil)
	_ runtime.RunSandboxBeginner    = (*RunRegistry)(nil)
	_ runtime.RunSandboxRetirer     = (*RunRegistry)(nil)
	_ runtime.RunSandboxRecovery    = (*RunRegistry)(nil)
	_ runtime.RunSandboxLogArchiver = (*RunRegistry)(nil)
)

func NewRunRegistry(ops runOperations) *RunRegistry {
	return &RunRegistry{runOperations: ops}
}

func (r *RunRegistry) BeginRunSandbox(info runtime.RunSandboxInfo) error {
	return r.BeginRunRegistration(info)
}

func (r *RunRegistry) RegisterRunSandbox(info runtime.RunSandboxInfo) {
	r.RegisterRunRegistration(info)
}
