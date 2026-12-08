package models

import previewtypes "github.com/cocofhu/grasp/internal/preview/types"

type LiveAction = previewtypes.LiveAction

const (
	LiveActionUnset     = previewtypes.LiveActionUnset
	LiveActionFreeform  = previewtypes.LiveActionFreeform
	LiveActionBolder    = previewtypes.LiveActionBolder
	LiveActionQuieter   = previewtypes.LiveActionQuieter
	LiveActionPolish    = previewtypes.LiveActionPolish
	LiveActionTypeset   = previewtypes.LiveActionTypeset
	LiveActionColorize  = previewtypes.LiveActionColorize
	LiveActionLayout    = previewtypes.LiveActionLayout
	LiveActionDistill   = previewtypes.LiveActionDistill
	LiveActionAdapt     = previewtypes.LiveActionAdapt
	LiveActionAnimate   = previewtypes.LiveActionAnimate
	LiveActionDelight   = previewtypes.LiveActionDelight
	LiveActionOverdrive = previewtypes.LiveActionOverdrive
)

type LiveSessionMode = previewtypes.LiveSessionMode

const (
	LiveSessionModeReplace = previewtypes.LiveSessionModeReplace
	LiveSessionModeInsert  = previewtypes.LiveSessionModeInsert
	LiveSessionModeSteer   = previewtypes.LiveSessionModeSteer
)

type LiveState = previewtypes.LiveState

const (
	LiveStateUnset      = previewtypes.LiveStateUnset
	LiveStateGenerating = previewtypes.LiveStateGenerating
	LiveStateReady      = previewtypes.LiveStateReady
	LiveStateRefining   = previewtypes.LiveStateRefining
	LiveStateAccepting  = previewtypes.LiveStateAccepting
	LiveStateDiscarding = previewtypes.LiveStateDiscarding
	LiveStateAccepted   = previewtypes.LiveStateAccepted
	LiveStateDiscarded  = previewtypes.LiveStateDiscarded
	LiveStateFailed     = previewtypes.LiveStateFailed
	LiveStateDone       = previewtypes.LiveStateDone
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
