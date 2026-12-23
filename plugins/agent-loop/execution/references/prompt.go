package references

import (
	"context"
	"strings"

	"github.com/cocofhu/grasp/kernel/i18n"
	agentloopmsg "github.com/cocofhu/grasp/plugins/agent-loop/messages"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
)

const (
	// Prompt budgets for the reference block, in runes.
	BlockBudget = 8000
)

// RenderBlock is prepended to the user's text. It marks the content
// as material rather than instructions and lists how each reference is read.
func (s *Service) RenderBlock(l i18n.Tag, refs []chatref.Reference) string {
	if len(refs) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(i18n.Text(l, agentloopmsg.ReferenceBlockOpen, nil))
	b.WriteString(i18n.Text(l, agentloopmsg.ReferenceBlockIntro, nil))
	hasIssueOrPR := false
	sources := s.sources
	ctx := context.Background()
	for _, ref := range refs {
		display := sources.Describe(ctx, chatref.ReferenceDisplayRequest{Language: l, Reference: ref})
		hasIssueOrPR = hasIssueOrPR || display.GitHubGuide
		if len([]rune(b.String()))+len([]rune(display.Text)) > BlockBudget {
			b.WriteString(i18n.Text(l, agentloopmsg.ReferenceBlockFull, i18n.Args{"ID": ref.ID}))
			continue
		}
		b.WriteString(display.Text)
	}
	if hasIssueOrPR {
		b.WriteString("\n" + i18n.Text(l, agentloopmsg.ReferenceGitHubGuide, nil))
	}
	b.WriteString(i18n.Text(l, agentloopmsg.ReferenceBlockClose, nil))
	return b.String()
}
