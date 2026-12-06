package nodereg

import (
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
)

// TestVerdict fails when any case failed, test_result.json is malformed, or a
// non-empty plan is not fully covered by passed plan_coverage evidence.
func TestVerdict(l lang.Tag, content, planJSON string) (bool, string) {
	n := mcp.TestFailedCount(content)
	if n < 0 {
		return false, prompts.Text(l, prompts.VerdictTestResultUnreadable, nil)
	}
	if n > 0 {
		return false, prompts.Text(l, prompts.VerdictTestsFailed, prompts.Args{"Failed": n})
	}
	if ok, reason := mcp.PlanCoverageOK(l, content, planJSON); !ok {
		return false, reason
	}
	return true, ""
}

// ReviewVerdict fails on request_changes / reject or a malformed review.json.
func ReviewVerdict(l lang.Tag, content string) (bool, string) {
	verdict, ok := mcp.ReviewVerdictOK(content)
	if !ok {
		return false, prompts.Text(l, prompts.VerdictReviewInvalid, nil)
	}
	switch verdict {
	case string(models.ReviewDecisionRequestChanges):
		return false, prompts.Text(l, prompts.VerdictReviewRequestChanges, nil)
	case string(models.ReviewDecisionReject):
		return false, prompts.Text(l, prompts.VerdictReviewReject, nil)
	default:
		return true, ""
	}
}
