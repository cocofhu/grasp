package engine

// outputCardKind is the type tag of an output card. The web client also maps historical Chinese labels.
//
//grasp:enum
type outputCardKind string

const (
	cardKindStructured outputCardKind = "structured"
	cardKindCustom     outputCardKind = "custom"
	cardKindMarkdown   outputCardKind = "markdown"
	cardKindFailed     outputCardKind = "failed"
)

// outputCardStatus records whether an output card resolved successfully.
//
//grasp:enum
type outputCardStatus string

const (
	cardStatusOK     outputCardStatus = "ok"
	cardStatusFailed outputCardStatus = "failed"
)

// outputSourceKind identifies how an output template refers to its source.
//
//grasp:enum
type outputSourceKind string

const (
	outputSourceKindNode     outputSourceKind = "node"
	outputSourceKindArtifact outputSourceKind = "artifact"
	outputSourceKindUnknown  outputSourceKind = "unknown"
)
