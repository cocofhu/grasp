// Package api defines inputs and shared values for the Sandbox domain.
package api

import "errors"

// ErrCapacity matches a reservation rejected by the shared sandbox limit.
var ErrCapacity = errors.New("sandbox capacity full")

// RunRegistration describes a per-run node sandbox so it can be recorded in the
// platform sandbox store and shown in the sandbox UI while the node runs.
type RunRegistration struct {
	Name           string
	Profile        string
	RunID          string
	WorkflowID     string
	WorkflowName   string
	NodeID         string
	Host           string
	ACPPort        int
	CodeServerPort int
	RepoURL        string
	// HomeDir is the host cursor-home dir bind-mounted into the container; the
	// store keeps it so it can be removed when the sandbox is finally destroyed.
	HomeDir string
	// Token is the run-scoped secret also injected as container PASSWORD for
	// code-server; SandboxProxy uses it for IDE auto-login.
	Token string
	// Shared marks the run's shared sandbox.
	Shared bool
}

// RunCleanupResident identifies a sandbox whose cancellation is already recorded.
type RunCleanupResident struct {
	ID   uint
	Name string
}
