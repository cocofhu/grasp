package models

import (
	"github.com/cocofhu/grasp/internal/agentcapabilities"
	workflowgraph "github.com/cocofhu/grasp/internal/workflowgraph/models"
)

type VariableType = workflowgraph.VariableType

const (
	VariableTypeUnset     = workflowgraph.VariableTypeUnset
	VariableTypeString    = workflowgraph.VariableTypeString
	VariableTypeParagraph = workflowgraph.VariableTypeParagraph
	VariableTypeNumber    = workflowgraph.VariableTypeNumber
	VariableTypeBool      = workflowgraph.VariableTypeBool
	VariableTypeSelect    = workflowgraph.VariableTypeSelect
)

// RunVariableType records the type of a variable stored for a run. It also
// includes the historical numeric label generated for runtime-only values.
//
//grasp:enum
type RunVariableType string

const (
	RunVariableTypeUnset     RunVariableType = ""
	RunVariableTypeString    RunVariableType = "string"
	RunVariableTypeParagraph RunVariableType = "paragraph"
	RunVariableTypeNumber    RunVariableType = "number"
	RunVariableTypeBool      RunVariableType = "bool"
	RunVariableTypeSelect    RunVariableType = "select"
	RunVariableTypeInt       RunVariableType = "int"
)

// FormFieldType identifies the input control in a ReactFormField.
//
//grasp:enum
type FormFieldType string

const (
	FormFieldTypeUnset FormFieldType = ""
	FormFieldTypeText  FormFieldType = "text"
	FormFieldTypeURL   FormFieldType = "url"
)

type Interaction = agentcapabilities.Interaction

const (
	InteractionUnset   = agentcapabilities.InteractionUnset
	InteractionAuto    = agentcapabilities.InteractionAuto
	InteractionClarify = agentcapabilities.InteractionClarify
)

// AuditOutcome is the recorded result in AuditEvent.Outcome.
//
//grasp:enum
type AuditOutcome string

const (
	AuditOutcomeOK   AuditOutcome = "ok"
	AuditOutcomeFail AuditOutcome = "fail"
)

// CallerKind is the attribution class in AuditEvent.CallerKind.
//
//grasp:enum
type CallerKind string

const (
	CallerKindUnset    CallerKind = ""
	CallerKindMember   CallerKind = "member"
	CallerKindAPIKey   CallerKind = "apikey"
	CallerKindSystem   CallerKind = "system"
	CallerKindExternal CallerKind = "external"
)

// VersionSource records how a WorkflowVersion was created.
//
//grasp:enum
type VersionSource string

const (
	VersionSourceSave    VersionSource = "save"
	VersionSourceRestore VersionSource = "restore"
	VersionSourceImport  VersionSource = "import"
)

// HandoffSource identifies the author in UpstreamHandoff.Source.
//
//grasp:enum
type HandoffSource string

const (
	HandoffSourceUnset    HandoffSource = ""
	HandoffSourceAgent    HandoffSource = "agent"
	HandoffSourcePlatform HandoffSource = "platform"
)

// PreviewIssueStatus is the state of a feedback item in PreviewIssue.Status.
//
//grasp:enum
type PreviewIssueStatus string

const (
	PreviewIssueStatusOpen     PreviewIssueStatus = "open"
	PreviewIssueStatusResolved PreviewIssueStatus = "resolved"
)

// PreviewPortKind identifies the endpoint registered in RunPreviewPort.Kind.
//
//grasp:enum
type PreviewPortKind string

const (
	PreviewPortKindUnset PreviewPortKind = ""
	PreviewPortKindPort  PreviewPortKind = "port"
	PreviewPortKindURL   PreviewPortKind = "url"
)

// WorkspaceChangeKind identifies the owner of a change baseline or snapshot.
//
//grasp:enum
type WorkspaceChangeKind string

const (
	WorkspaceChangesSolo WorkspaceChangeKind = "solo"
	WorkspaceChangesRun  WorkspaceChangeKind = "run"
)

// WorkspaceChangeStatus is the raw Git diff status letter in WorkspaceChangePath.Status.
//
//grasp:enum
type WorkspaceChangeStatus string

const (
	WorkspaceChangeStatusAdded      WorkspaceChangeStatus = "A"
	WorkspaceChangeStatusDeleted    WorkspaceChangeStatus = "D"
	WorkspaceChangeStatusModified   WorkspaceChangeStatus = "M"
	WorkspaceChangeStatusRenamed    WorkspaceChangeStatus = "R"
	WorkspaceChangeStatusCopied     WorkspaceChangeStatus = "C"
	WorkspaceChangeStatusTypeChange WorkspaceChangeStatus = "T"
)

// PriorityLabel is the API label for the stored integer run priority.
//
//grasp:enum
type PriorityLabel string

const (
	PriorityLabelUnset  PriorityLabel = ""
	PriorityLabelLow    PriorityLabel = "low"
	PriorityLabelNormal PriorityLabel = "normal"
	PriorityLabelHigh   PriorityLabel = "high"
)
