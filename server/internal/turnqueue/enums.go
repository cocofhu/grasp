package turnqueue

// SteerOutcome records where a steered item went.
//
//grasp:enum
type SteerOutcome string

const (
	// SteerOutcomeJoined: the item became part of the active turn.
	SteerOutcomeJoined SteerOutcome = "joined"
	// SteerOutcomeNext: the item moved to the head of the queue; an active
	// turn that could not take input at all was interrupted.
	SteerOutcomeNext SteerOutcome = "next"
	// SteerOutcomeQueued: the active turn did not take the item; it waits at
	// the head of the queue for that turn to finish.
	SteerOutcomeQueued SteerOutcome = "queued"
	SteerOutcomeUnset  SteerOutcome = ""
	// Only used on the internal edit reply. It is never a completed receipt.
	unconfirmedEdit SteerOutcome = "unconfirmed"
)

// SteerMark describes an item waiting for delivery to the active turn.
//
//grasp:enum
type SteerMark string

const (
	// SteerMarkPending: the item is being offered to the active turn.
	SteerMarkPending SteerMark = "pending"
	// SteerMarkQueued: the active turn did not take the item; it runs once
	// that turn finishes.
	SteerMarkQueued SteerMark = "queued"
	SteerMarkNone   SteerMark = ""
)
