package previewtypes

// PreviewPortKind identifies the endpoint registered in SessionPreviewPort.Kind.
//
//grasp:enum
type PreviewPortKind string

const (
	PreviewPortKindUnset PreviewPortKind = ""
	PreviewPortKindPort  PreviewPortKind = "port"
	PreviewPortKindURL   PreviewPortKind = "url"
)

// PreviewIssueStatus is the state of a feedback item in PreviewIssue.Status.
//
//grasp:enum
type PreviewIssueStatus string

const (
	PreviewIssueStatusOpen     PreviewIssueStatus = "open"
	PreviewIssueStatusResolved PreviewIssueStatus = "resolved"
)
