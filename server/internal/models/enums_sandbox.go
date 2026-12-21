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

// SandboxPurpose identifies the owner of a Sandbox.
//
//grasp:enum
type SandboxPurpose string

const (
	SandboxPurposeRun SandboxPurpose = "run"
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

// SandboxRecoveryPhase is the durable step of a launch, archive, release or resume.
//
//grasp:enum
type SandboxRecoveryPhase string

const (
	SandboxRecoveryPhaseUnset     SandboxRecoveryPhase = ""
	SandboxRecoveryPhasePreparing SandboxRecoveryPhase = "preparing"
	SandboxRecoveryPhaseLaunching SandboxRecoveryPhase = "launching"
	SandboxRecoveryPhaseAdopted   SandboxRecoveryPhase = "adopted"
	SandboxRecoveryPhaseArchiving SandboxRecoveryPhase = "archiving"
	SandboxRecoveryPhaseReleasing SandboxRecoveryPhase = "releasing"
	SandboxRecoveryPhaseResumed   SandboxRecoveryPhase = "resumed"
)
