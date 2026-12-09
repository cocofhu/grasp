package session

import (
	"context"
	"strconv"
	"strings"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	refapi "github.com/cocofhu/grasp/internal/reference/api"
)

const (
	// Prompt budgets for the reference block, in runes.
	referenceBlockBudget   = 8000
	referenceSummaryBudget = 2000
)

// ReferenceInput is what the client may send: the kind and a stable target.
// Titles, states and URLs are always resolved by the server.
type ReferenceInput = refapi.ReferenceInput

// renderReferenceBlock is prepended to the user's text. It marks the content
// as material rather than instructions and lists how each reference is read.
func (s *SoloService) renderReferenceBlock(l lang.Tag, refs []models.MessageReference) string {
	if len(refs) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(prompts.Text(l, prompts.ReferenceBlockOpen, nil))
	b.WriteString(prompts.Text(l, prompts.ReferenceBlockIntro, nil))
	hasIssueOrPR := false
	sources := s.references()
	ctx := context.Background()
	for _, ref := range refs {
		display := sources.Describe(ctx, refapi.DisplayRequest{Language: l, Reference: ref})
		hasIssueOrPR = hasIssueOrPR || display.GitHubGuide
		if len([]rune(b.String()))+len([]rune(display.Text)) > referenceBlockBudget {
			b.WriteString(prompts.Text(l, prompts.ReferenceBlockFull, prompts.Args{"ID": ref.ID}))
			continue
		}
		b.WriteString(display.Text)
	}
	if hasIssueOrPR {
		b.WriteString("\n" + prompts.Text(l, prompts.ReferenceGitHubGuide, nil))
	}
	b.WriteString(prompts.Text(l, prompts.ReferenceBlockClose, nil))
	return b.String()
}

func (s *SoloService) renderSoloReference(l lang.Tag, ref models.MessageReference) string {
	entry := prompts.Args{"ID": ref.ID, "Title": ref.Title}
	switch ref.Error {
	case "":
	case models.ReferenceErrorDeleted:
		return prompts.Text(l, prompts.ReferenceSessionDeleted, entry)
	default:
		return prompts.Text(l, prompts.ReferenceSessionUnavailable, entry)
	}
	var b strings.Builder
	entry["Messages"] = ref.Messages
	b.WriteString(prompts.Text(l, prompts.ReferenceSessionEntry, entry))
	if !ref.CreatedAt.IsZero() {
		b.WriteString(prompts.Text(l, prompts.ReferenceSessionSnapshot, prompts.Args{"At": ref.CreatedAt.Local().Format("2006-01-02 15:04")}))
	}
	b.WriteString(")\n")
	summary := strings.TrimSpace(s.referenceSummary(l, ref))
	if runes := []rune(summary); len(runes) > referenceSummaryBudget {
		summary = string(runes[:referenceSummaryBudget]) + prompts.Text(l, prompts.ReferenceSessionTruncated, nil)
	}
	if summary != "" {
		b.WriteString("  " + strings.ReplaceAll(summary, "\n", "\n  ") + "\n")
	}
	b.WriteString(prompts.Text(l, prompts.ReferenceSessionFull, prompts.Args{"Ref": strconv.Quote(ref.ID)}))
	return b.String()
}
