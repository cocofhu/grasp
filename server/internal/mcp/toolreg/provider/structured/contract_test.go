package structured

import (
	"testing"

	"github.com/cocofhu/grasp/internal/mcp/toolreg/api"
	"github.com/cocofhu/grasp/internal/mcp/toolreg/toolregtest"
)

func TestProviderContract(t *testing.T) {
	toolregtest.RunContractTests(t, func() []api.Tool {
		return Tools(Actions{
			SetClarifiedRequirement: toolregtest.Action(t, "set_clarified_requirement"),
			GetClarifiedRequirement: toolregtest.Action(t, "get_clarified_requirement"),
			SetRootCause:            toolregtest.Action(t, "set_root_cause"),
			GetRootCause:            toolregtest.Action(t, "get_root_cause"),
			SetResearch:             toolregtest.Action(t, "set_research"),
			GetResearch:             toolregtest.Action(t, "get_research"),
			SetTestResult:           toolregtest.Action(t, "set_test_result"),
			GetTestResult:           toolregtest.Action(t, "get_test_result"),
			SetReview:               toolregtest.Action(t, "set_review"),
			GetReview:               toolregtest.Action(t, "get_review"),
			SetImplementationResult: toolregtest.Action(t, "set_implementation_result"),
			GetImplementationResult: toolregtest.Action(t, "get_implementation_result"),
			SetMergeRequest:         toolregtest.Action(t, "set_merge_request"),
			GetMergeRequest:         toolregtest.Action(t, "get_merge_request"),
			SetPreflight:            toolregtest.Action(t, "set_preflight"),
			GetPreflight:            toolregtest.Action(t, "get_preflight"),
		})
	})
}
