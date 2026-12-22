package references

import (
	"context"
	"strings"

	"github.com/cocofhu/grasp/internal/conversationwire"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
)

const (
	// Prompt budgets for the reference block, in runes.
	BlockBudget = 8000
)

// RenderBlock is prepended to the user's text. It marks the content
// as material rather than instructions and lists how each reference is read.
func (s *Service) RenderBlock(l lang.Tag, refs []models.MessageReference) string {
	if len(refs) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(prompts.Text(l, prompts.ReferenceBlockOpen, nil))
	b.WriteString(prompts.Text(l, prompts.ReferenceBlockIntro, nil))
	hasIssueOrPR := false
	sources := s.sources
	ctx := context.Background()
	for _, ref := range refs {
		display := sources.Describe(ctx, conversationwire.ReferenceDisplayRequest{Language: l, Reference: ref})
		hasIssueOrPR = hasIssueOrPR || display.GitHubGuide
		if len([]rune(b.String()))+len([]rune(display.Text)) > BlockBudget {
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
