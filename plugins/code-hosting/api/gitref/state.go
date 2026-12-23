package gitref

// ReferenceState records the external GitHub state in MessageReference.State.
//
//grasp:enum
type ReferenceState string

const (
	ReferenceStateUnset  ReferenceState = ""
	ReferenceStateOpen   ReferenceState = "open"
	ReferenceStateClosed ReferenceState = "closed"
	ReferenceStateMerged ReferenceState = "merged"
)
