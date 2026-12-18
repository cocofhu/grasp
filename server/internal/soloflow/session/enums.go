package session

import "github.com/cocofhu/grasp/internal/conversationwire"

// SoloPhase tracks a live Solo turn's progress.
//
//grasp:enum
type SoloPhase string

const (
	SoloPhasePreparing SoloPhase = "preparing"
	SoloPhaseRunning   SoloPhase = "running"
	SoloPhaseIdle      SoloPhase = ""
)

// SoloEvent identifies Solo-specific stream messages.
//
//grasp:enum
type SoloEvent string

const (
	SoloEventStatus           SoloEvent = "status"
	SoloEventPhase            SoloEvent = "phase"
	SoloEventModel            SoloEvent = "model"
	SoloEventExecution        SoloEvent = "execution"
	SoloEventArtifact         SoloEvent = "artifact"
	SoloEventWorkspaceChanged SoloEvent = "workspace_changed"
)

const referenceHintNoRepo = conversationwire.NoRepository

const (
	// SoloListFilter selects which Solo session statuses to list.
	SoloListFilterUnset  = ""
	SoloListFilterActive = "active"
)
