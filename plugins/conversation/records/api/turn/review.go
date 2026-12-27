package turn

// ActionKind is a dispatch classification, never a tool's display title.
//
//grasp:enum
type ActionKind string

const (
	ActionNone    ActionKind = ""
	ActionSend    ActionKind = "send"
	ActionPublish ActionKind = "publish"
	ActionHandoff ActionKind = "handoff"
	ActionWrite   ActionKind = "write"
)

// Action identifies one delivered call without exposing its arguments.
type Action struct {
	CallID string     `json:"callId"`
	Kind   ActionKind `json:"kind"`
}

// ActionReview addresses the waiters frozen when TurnID retired.
type ActionReview struct {
	TurnID  string   `json:"turnId"`
	Actions []Action `json:"actions"`
	Waiting int      `json:"waiting"`
}

// ReviewChoice affects only the saved waiters. It cannot resolve a tool call.
//
//grasp:enum
type ReviewChoice string

const (
	ReviewContinue ReviewChoice = "continue"
	ReviewCancel   ReviewChoice = "cancel"
)
