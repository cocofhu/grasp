package models

import (
	previewtypes "github.com/cocofhu/grasp/internal/models/preview"
)

//grasp:enum
type FormFieldType string

const (
	FormFieldTypeUnset FormFieldType = ""
	FormFieldTypeText  FormFieldType = "text"
	FormFieldTypeURL   FormFieldType = "url"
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
