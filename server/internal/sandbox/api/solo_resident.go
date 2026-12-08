package api

import (
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
)

// SoloRecoverySession contains the saved selection needed to resume a resident.
type SoloRecoverySession struct {
	Status                 models.SoloStatus
	Language               lang.Tag
	AppliedModelSet        bool
	AppliedModelID         string
	InitialModelID         string
	AppliedReasoningEffort string
	AppliedServiceTier     string
}
