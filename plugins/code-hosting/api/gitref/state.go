package gitref

// ReferenceState records the external GitHub state in MessageReference.State.
//
//grasp:enum
type ReferenceState string

const (
	ReferenceStateOpen   ReferenceState = "open"
	ReferenceStateClosed ReferenceState = "closed"
	ReferenceStateMerged ReferenceState = "merged"
)
