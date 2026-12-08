package previewtypes

// PreviewPortKind identifies the endpoint registered in RunPreviewPort.Kind.
//
//grasp:enum
type PreviewPortKind string

const (
	PreviewPortKindUnset PreviewPortKind = ""
	PreviewPortKindPort  PreviewPortKind = "port"
	PreviewPortKindURL   PreviewPortKind = "url"
)
