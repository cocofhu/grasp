package api

import "github.com/cocofhu/grasp/internal/apperr"

// VisitSelection is the next model choice on one persisted run visit.
type VisitSelection struct {
	ID            uint
	RunID, NodeID string
	Iteration     int
	Done          bool
	VisitModelFields
}

type VisitModelFields struct {
	CurrentConfigurationID string
	CurrentModelID         string
	CurrentModelSet        bool
	CurrentReasoningEffort string
	CurrentServiceTier     string
	ModelNotice            apperr.Code
}

type VisitSelectionStore interface {
	Read(runID, nodeID string, iteration int) (VisitSelection, error)
	Write(id uint, fields VisitModelFields) error
}
