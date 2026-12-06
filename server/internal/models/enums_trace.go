package models

// TraceEvent is the event recorded in a run's TraceEntry.
//
//grasp:enum
type TraceEvent string

const (
	TraceEventAnnotationArtifactWrite TraceEvent = "annotation_artifact_write"
	TraceEventArtifactEdit            TraceEvent = "artifact_edit"
	TraceEventEnter                   TraceEvent = "enter"
	TraceEventExit                    TraceEvent = "exit"
	TraceEventPause                   TraceEvent = "pause"
	TraceEventReattach                TraceEvent = "reattach"
	TraceEventResume                  TraceEvent = "resume"
	TraceEventRollback                TraceEvent = "rollback"
	TraceEventTransition              TraceEvent = "transition"
)
