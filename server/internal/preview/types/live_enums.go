package previewtypes

// LiveAction names a design action chosen for a live request or session.
//
//grasp:enum
type LiveAction string

const (
	LiveActionUnset     LiveAction = ""
	LiveActionFreeform  LiveAction = "freeform"
	LiveActionBolder    LiveAction = "bolder"
	LiveActionQuieter   LiveAction = "quieter"
	LiveActionPolish    LiveAction = "polish"
	LiveActionTypeset   LiveAction = "typeset"
	LiveActionColorize  LiveAction = "colorize"
	LiveActionLayout    LiveAction = "layout"
	LiveActionDistill   LiveAction = "distill"
	LiveActionAdapt     LiveAction = "adapt"
	LiveActionAnimate   LiveAction = "animate"
	LiveActionDelight   LiveAction = "delight"
	LiveActionOverdrive LiveAction = "overdrive"
)

// LiveSessionMode describes how a LiveSession edits a preview.
//
//grasp:enum
type LiveSessionMode string

const (
	LiveSessionModeReplace LiveSessionMode = "replace"
	LiveSessionModeInsert  LiveSessionMode = "insert"
	LiveSessionModeSteer   LiveSessionMode = "steer"
)

// LiveState tracks the lifecycle of a LiveSession.
//
//grasp:enum
type LiveState string

const (
	LiveStateUnset      LiveState = ""
	LiveStateGenerating LiveState = "generating"
	LiveStateReady      LiveState = "ready"
	LiveStateRefining   LiveState = "refining"
	LiveStateAccepting  LiveState = "accepting"
	LiveStateDiscarding LiveState = "discarding"
	LiveStateAccepted   LiveState = "accepted"
	LiveStateDiscarded  LiveState = "discarded"
	LiveStateFailed     LiveState = "failed"
	LiveStateDone       LiveState = "done"
)
