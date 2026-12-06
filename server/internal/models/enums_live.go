package models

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

// LiveOp identifies a request in LiveEvent.Op.
//
//grasp:enum
type LiveOp string

const (
	LiveOpGenerate    LiveOp = "generate"
	LiveOpInsert      LiveOp = "insert"
	LiveOpSteer       LiveOp = "steer"
	LiveOpRefine      LiveOp = "refine"
	LiveOpAccept      LiveOp = "accept"
	LiveOpDiscard     LiveOp = "discard"
	LiveOpMountFailed LiveOp = "mount_failed"
)

// LiveMarkKind identifies a drawn region or pinned note in LiveMark.Kind.
//
//grasp:enum
type LiveMarkKind string

const (
	LiveMarkKindDraw LiveMarkKind = "draw"
	LiveMarkKindNote LiveMarkKind = "note"
)

// LiveScope selects the preview scope in LiveEvent.Scope.
//
//grasp:enum
type LiveScope string

const (
	LiveScopeUnset LiveScope = ""
	LiveScopePage  LiveScope = "page"
)

// LivePosition selects the insertion side in LiveEvent.Position.
//
//grasp:enum
type LivePosition string

const (
	LivePositionUnset  LivePosition = ""
	LivePositionBefore LivePosition = "before"
	LivePositionAfter  LivePosition = "after"
)
