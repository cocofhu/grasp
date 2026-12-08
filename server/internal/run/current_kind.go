package run

// CurrentKind classifies the current node shown on a run.
//
//grasp:enum
type CurrentKind string

const (
	CurrentKindAgent    CurrentKind = "agent"
	CurrentKindGate     CurrentKind = "gate"
	CurrentKindClarify  CurrentKind = "clarify"
	CurrentKindReview   CurrentKind = "review"
	CurrentKindTakeover CurrentKind = "takeover"
)
