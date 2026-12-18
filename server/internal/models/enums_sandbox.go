package models

// SoloNodeID is the synthetic node identifier used for Solo preview resources.
const SoloNodeID = "solo"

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

// SandboxStartState tracks initial reservations outside the normal create path.
// Checking retains capacity until an authoritative gateway lookup settles the start.
//
//grasp:enum
type SandboxStartState string

const (
	SandboxStartNormal   SandboxStartState = ""
	SandboxStartChecking SandboxStartState = "checking"
	SandboxStartReleased SandboxStartState = "released"
)

// SandboxPurpose identifies the owner of a Sandbox.
//
//grasp:enum
type SandboxPurpose string

const (
	// SandboxPurposeSolo records ownership; lifecycle policy is shared by all purposes.
	SandboxPurposeSolo SandboxPurpose = "solo"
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
