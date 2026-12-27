package handlers_test

import "github.com/cocofhu/grasp/plugins/agent/api/grants"

var (
	testClarifyCaps = &grants.AgentCapabilities{Tools: []string{grants.ToolAskQuestion, grants.ToolSetPreview}}
	testPreviewCaps = &grants.AgentCapabilities{Tools: []string{grants.ToolSetPreview}}
	testReviewCaps  = &grants.AgentCapabilities{Tools: []string{"register_artifact"}}
	testAutoCaps    = &grants.AgentCapabilities{}
)
