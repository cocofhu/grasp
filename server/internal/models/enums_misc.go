package models

import (
	previewtypes "github.com/cocofhu/grasp/internal/preview/types"
)

//grasp:enum
type FormFieldType string

const (
	FormFieldTypeUnset FormFieldType = ""
	FormFieldTypeText  FormFieldType = "text"
	FormFieldTypeURL   FormFieldType = "url"
)

const ()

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

// HandoffSource identifies the author in UpstreamHandoff.Source.
//
//grasp:enum
type HandoffSource string

const (
	HandoffSourceUnset    HandoffSource = ""
	HandoffSourceAgent    HandoffSource = "agent"
	HandoffSourcePlatform HandoffSource = "platform"
)

type PreviewIssueStatus = previewtypes.PreviewIssueStatus

const (
	PreviewIssueStatusOpen     = previewtypes.PreviewIssueStatusOpen
	PreviewIssueStatusResolved = previewtypes.PreviewIssueStatusResolved
)

type PreviewPortKind = previewtypes.PreviewPortKind

const (
	PreviewPortKindUnset = previewtypes.PreviewPortKindUnset
	PreviewPortKindPort  = previewtypes.PreviewPortKindPort
	PreviewPortKindURL   = previewtypes.PreviewPortKindURL
)

// WorkspaceChangeKind identifies the owner of a change baseline or snapshot.
//
//grasp:enum
type WorkspaceChangeKind string

const (
	WorkspaceChangesSpace WorkspaceChangeKind = "space"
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
