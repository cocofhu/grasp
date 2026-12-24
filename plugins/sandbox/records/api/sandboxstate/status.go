package sandboxstate

// SandboxObservationStatus records a live gateway or driver probe result.
//
//grasp:enum
type SandboxObservationStatus string

const (
	SandboxObservationRunning  SandboxObservationStatus = "running"
	SandboxObservationStopped  SandboxObservationStatus = "stopped"
	SandboxObservationExited   SandboxObservationStatus = "exited"
	SandboxObservationNotFound SandboxObservationStatus = "not_found"
	SandboxObservationUnknown  SandboxObservationStatus = "unknown"
	SandboxObservationCreating SandboxObservationStatus = "creating"
	SandboxObservationPending  SandboxObservationStatus = "pending"
	SandboxObservationError    SandboxObservationStatus = "error"
)

// SandboxGatewayStatus is the lifecycle state stored by the sandbox gateway.
//
//grasp:enum
type SandboxGatewayStatus string

const (
	SandboxGatewayPulling  SandboxGatewayStatus = "pulling"
	SandboxGatewayCreating SandboxGatewayStatus = "creating"
	SandboxGatewayRunning  SandboxGatewayStatus = "running"
	SandboxGatewayStopped  SandboxGatewayStatus = "stopped"
	SandboxGatewayStopping SandboxGatewayStatus = "stopping"
	SandboxGatewayDeleting SandboxGatewayStatus = "deleting"
	SandboxGatewayError    SandboxGatewayStatus = "error"
)

// SandboxStatus tracks the lifecycle of a guest container in Sandbox.Status.
//
//grasp:enum
type SandboxStatus string

const (
	SandboxStatusPulling  SandboxStatus = "pulling"
	SandboxStatusCreating SandboxStatus = "creating"
	SandboxStatusRunning  SandboxStatus = "running"
	SandboxStatusStopped  SandboxStatus = "stopped"
	SandboxStatusError    SandboxStatus = "error"
	SandboxStatusSaving   SandboxStatus = "saving"
	SandboxStatusResuming SandboxStatus = "resuming"
	SandboxStatusDeleting SandboxStatus = "deleting"
)

// SandboxStartState tracks initial project reservations. Allocating is a
// renewable lease held by the controller performing the gateway request.
// Checking retains capacity until an authoritative gateway lookup settles the start.
// Discarding pins the rejected guest ID until its deletion is confirmed.
// Late pins a separate allocation that arrived after its reservation expired.
//
//grasp:enum
type SandboxStartState string

const (
	SandboxStartNormal     SandboxStartState = ""
	SandboxStartAllocating SandboxStartState = "allocating"
	SandboxStartChecking   SandboxStartState = "checking"
	SandboxStartDiscarding SandboxStartState = "discarding"
	SandboxStartReleased   SandboxStartState = "released"
	SandboxStartLate       SandboxStartState = "late"
)

// SandboxRecoveryKind describes the backup format in Sandbox.RecoveryKind.
//
//grasp:enum
type SandboxRecoveryKind string

const (
	SandboxRecoveryKindUnset    SandboxRecoveryKind = ""
	SandboxRecoveryKindFiles    SandboxRecoveryKind = "files"
	SandboxRecoveryKindSnapshot SandboxRecoveryKind = "snapshot"
)

// SandboxRecoveryPhase is the archive or release step in Sandbox.RecoveryPhase.
//
//grasp:enum
type SandboxRecoveryPhase string

const (
	SandboxRecoveryPhaseUnset     SandboxRecoveryPhase = ""
	SandboxRecoveryPhaseArchiving SandboxRecoveryPhase = "archiving"
	SandboxRecoveryPhaseReleasing SandboxRecoveryPhase = "releasing"
)
