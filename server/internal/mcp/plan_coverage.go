package mcp

import (
	"encoding/json"
	"strings"

	"github.com/cocofhu/grasp/internal/lang"
	s "github.com/cocofhu/grasp/internal/mcp/structured"
	"github.com/cocofhu/grasp/internal/prompts"
)

// PlanCoverageOK checks test_result.json plan_coverage against plan.json leaves.
//
// Rules (aligned with clarified plan-fit gate):
//   - no plan / no leaves → pass (fail-open)
//   - with leaves: require plan_coverage covering every leaf exactly once,
//     each with passed=true, non-empty/non-whitespace evidence and at least one
//     referenced case in `cases`
//   - every referenced case must exist in cases[] and have status=passed, so a
//     leaf can't be marked passed on the strength of skipped or failed checks
//   - unknown or duplicate plan_id → fail
//
// Distinguishable reason strings help agents repair on exits.fail → implement.
func PlanCoverageOK(l lang.Tag, testJSON, planJSON string) (bool, string) {
	leaves := PlanLeafIDs(planJSON)
	if len(leaves) == 0 {
		return true, ""
	}

	var doc struct {
		Cases []struct {
			Name   string `json:"name"`
			Status string `json:"status"`
		} `json:"cases"`
		PlanCoverage []struct {
			PlanID   string   `json:"plan_id"`
			Passed   bool     `json:"passed"`
			Evidence string   `json:"evidence"`
			Cases    []string `json:"cases"`
		} `json:"plan_coverage"`
	}
	if json.Unmarshal([]byte(testJSON), &doc) != nil {
		return false, prompts.Text(l, prompts.MarkdownCoverageUnparsable, nil)
	}
	if len(doc.PlanCoverage) == 0 {
		return false, prompts.Text(l, prompts.MarkdownCoverageMissing, nil)
	}

	caseStatus := make(map[string]string, len(doc.Cases))
	for _, c := range doc.Cases {
		if name := strings.TrimSpace(c.Name); name != "" {
			caseStatus[name] = s.NormTestStatus(c.Status)
		}
	}
	leafSet := make(map[string]struct{}, len(leaves))
	for _, id := range leaves {
		leafSet[id] = struct{}{}
	}
	seen := make(map[string]struct{}, len(doc.PlanCoverage))
	for _, item := range doc.PlanCoverage {
		id := strings.TrimSpace(item.PlanID)
		if id == "" {
			return false, prompts.Text(l, prompts.MarkdownCoverageEmptyID, nil)
		}
		if _, ok := leafSet[id]; !ok {
			return false, prompts.Text(l, prompts.MarkdownCoverageUnknownID, prompts.Args{"ID": id})
		}
		if _, dup := seen[id]; dup {
			return false, prompts.Text(l, prompts.MarkdownCoverageDuplicateID, prompts.Args{"ID": id})
		}
		seen[id] = struct{}{}
		if !item.Passed {
			return false, prompts.Text(l, prompts.MarkdownCoverageNotPassed, prompts.Args{"ID": id})
		}
		if strings.TrimSpace(item.Evidence) == "" {
			return false, prompts.Text(l, prompts.MarkdownCoverageNoEvidence, prompts.Args{"ID": id})
		}
		if reason := coverageCasesProblem(l, id, item.Cases, caseStatus); reason != "" {
			return false, reason
		}
	}

	var missing []string
	for _, id := range leaves {
		if _, ok := seen[id]; !ok {
			missing = append(missing, id)
		}
	}
	if len(missing) > 0 {
		return false, prompts.Text(l, prompts.MarkdownCoverageUncovered, prompts.Args{"IDs": strings.Join(missing, ", ")})
	}
	return true, ""
}

// coverageCasesProblem returns the gate failure reason for one plan leaf's
// referenced cases, or "" when every reference exists and passed.
func coverageCasesProblem(l lang.Tag, id string, refs []string, caseStatus map[string]string) string {
	n := 0
	for _, ref := range refs {
		name := strings.TrimSpace(ref)
		if name == "" {
			continue
		}
		n++
		st, ok := caseStatus[name]
		if !ok {
			return prompts.Text(l, prompts.MarkdownCoverageCaseMissing, prompts.Args{"ID": id, "Case": name})
		}
		if st != string(s.TestResultStatusPassed) {
			return prompts.Text(l, prompts.MarkdownCoverageCaseFailed, prompts.Args{"ID": id, "Case": name, "Status": st})
		}
	}
	if n == 0 {
		return prompts.Text(l, prompts.MarkdownCoverageNoCases, prompts.Args{"ID": id})
	}
	return ""
}
