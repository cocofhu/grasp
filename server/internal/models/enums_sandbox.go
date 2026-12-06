package models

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

// SandboxRecoveryPhase is the archive or release step in Sandbox.RecoveryPhase.
//
//grasp:enum
type SandboxRecoveryPhase string

const (
	SandboxRecoveryPhaseUnset     SandboxRecoveryPhase = ""
	SandboxRecoveryPhaseArchiving SandboxRecoveryPhase = "archiving"
	SandboxRecoveryPhaseReleasing SandboxRecoveryPhase = "releasing"
)
