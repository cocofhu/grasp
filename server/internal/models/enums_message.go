package models

// ReactMessageRole is the speaker in ReactMessage.Role.
//
//grasp:enum
type ReactMessageRole string

const (
	ReactMessageRoleHuman ReactMessageRole = "human"
	ReactMessageRoleAgent ReactMessageRole = "agent"
)

// ReplyOutcome records the outcome of an Agent reply in ReactMessage.Outcome.
//
//grasp:enum
type ReplyOutcome string

const (
	OutcomeUnset       ReplyOutcome = ""
	OutcomeOK          ReplyOutcome = "ok"
	OutcomeEmpty       ReplyOutcome = "empty"
	OutcomeFailed      ReplyOutcome = "failed"
	OutcomeInterrupted ReplyOutcome = "interrupted"
	OutcomeDropped     ReplyOutcome = "dropped"
)

// ReplyFailureKind classifies a platform failure recorded on a reply.
//
//grasp:enum
type ReplyFailureKind string

const (
	ReplyFailureUnset              ReplyFailureKind = ""
	ReplyFailureClarifyOpen        ReplyFailureKind = "clarify_open_failed"
	ReplyFailureClarifyReply       ReplyFailureKind = "clarify_reply_failed"
	ReplyFailureClarifySessionLost ReplyFailureKind = "clarify_session_lost"
	ReplyFailureReviewEdit         ReplyFailureKind = "review_edit_failed"
	ReplyFailureInterrupted        ReplyFailureKind = "interrupted"
)
