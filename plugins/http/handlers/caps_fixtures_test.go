package handlers_test

import "github.com/cocofhu/grasp/internal/models"

var (
	testClarifyCaps = &models.AgentCapabilities{Tools: []string{models.ToolAskQuestion, models.ToolSetPreview}}
	testPreviewCaps = &models.AgentCapabilities{Tools: []string{models.ToolSetPreview}}
	testReviewCaps  = &models.AgentCapabilities{Tools: []string{"write_artifact"}}
	testAutoCaps    = &models.AgentCapabilities{}
)
