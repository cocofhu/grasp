package run

// CurrentKind classifies the current node shown on a run.
//
//grasp:enum
type CurrentKind string

const (
	CurrentKindAgent   CurrentKind = "agent"
	CurrentKindClarify CurrentKind = "clarify"
)
