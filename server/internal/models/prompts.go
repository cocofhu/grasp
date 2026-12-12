package models

import (
	"strings"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/prompts"
)

// StuckRetryNoteFor tells a node restarted after the platform stopped it as
// stuck why the last attempt ended and how to avoid it again.
func StuckRetryNoteFor(l lang.Tag, reason string) string {
	return prompts.Text(l, prompts.RuntimeStuckNote, prompts.Args{"Reason": reason})
}

func bulletList(items []string) string {
	var b strings.Builder
	for _, it := range items {
		b.WriteString("- ")
		b.WriteString(it)
		b.WriteString("\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

// PlanIncompleteRetryFor lists the plan items still not done.
func PlanIncompleteRetryFor(l lang.Tag, items []string) string {
	return prompts.Text(l, prompts.ContractPlanIncompleteRetry, prompts.Args{"Items": bulletList(items)})
}

// ClarifiedOpenQuestionsRetryFor lists the requirement's unresolved questions.
func ClarifiedOpenQuestionsRetryFor(l lang.Tag, items []string) string {
	return prompts.Text(l, prompts.ContractClarifiedOpenQuestionsRetry, prompts.Args{"Items": bulletList(items)})
}

// PreflightRetryFor renders the preflight re-prompt for reason.
func PreflightRetryFor(l lang.Tag, reason string) string {
	if strings.TrimSpace(reason) == "" {
		reason = prompts.Text(l, prompts.RuntimePreflightDefaultReason, nil)
	}
	return prompts.Text(l, prompts.ContractPreflightRetry, prompts.Args{"Reason": reason})
}

// StructuredRetryFor renders the missing-product re-prompt.
func StructuredRetryFor(l lang.Tag, name, tool string) string {
	return prompts.Text(l, prompts.ContractStructuredRetry, prompts.Args{"Name": name, "Tool": tool})
}

// ReviewCommitWrapUpFor renders the confirm-time git wrap-up for files.
func ReviewCommitWrapUpFor(l lang.Tag, files string) string {
	if strings.TrimSpace(files) == "" {
		files = prompts.Text(l, prompts.RuntimeReviewDefaultFiles, nil)
	}
	return prompts.Text(l, prompts.ContractReviewCommitWrapUp, prompts.Args{"Files": files})
}
