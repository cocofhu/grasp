package services

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/cocofhu/grasp/internal/apperr"
	hostingapi "github.com/cocofhu/grasp/internal/codehosting/api"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	refapi "github.com/cocofhu/grasp/internal/reference/api"

	"github.com/rs/zerolog/log"
	"gorm.io/gorm"
)

const (
	// Prompt budgets for the reference block, in runes.
	referenceBlockBudget   = 8000
	referenceSummaryBudget = 2000
)

// ReferenceInput is what the client may send: the kind and a stable target.
// Titles, states and URLs are always resolved by the server.
type ReferenceInput = refapi.ReferenceInput

func (s *SoloService) prepareGitHubReference(ctx context.Context, scope refapi.Scope, kind models.ReferenceKind, target string, discussion bool) (models.MessageReference, error) {
	t, ok := hostingapi.ParseGitHubTarget(target, nil)
	segment := hostingapi.GitHubURLSegment(target)
	if !ok || (segment != "" && (segment == hostingapi.GitHubDiscussionPath) != discussion) {
		return models.MessageReference{}, soloErrParams(http.StatusBadRequest, apperr.ReferenceGitHubInvalid,
			"unrecognized GitHub reference %q", map[string]any{"target": target}, target)
	}
	ref := models.MessageReference{Kind: kind, Target: t.String(), Title: t.String(), URL: t.URL(kind), Access: models.ReferenceAccessUnchecked}
	token := s.githubToken(scope.Repos, t.Owner, t.Repo)
	lookup := s.githubClient().Exact
	if discussion {
		if token == "" {
			return ref, nil
		}
		lookup = s.githubClient().ExactDiscussion
	}
	item, err := lookup(ctx, t, token)
	switch {
	case err == nil:
		ref.Kind, ref.Title, ref.State, ref.URL, ref.Access = item.Kind, item.Title, item.State, item.URL, models.ReferenceAccessOK
	case hostingapi.GitHubAccessDenied(err):
		ref.Access, ref.Error = models.ReferenceAccessDenied, string(hostingapi.GitHubErrorCode(err))
	default:
		log.Debug().Err(err).Str("target", ref.Target).Msg("github reference access check skipped")
	}
	return ref, nil
}

func (s *SoloService) pinArtifactReference(ctx context.Context, _ refapi.Scope, ref models.MessageReference) models.MessageReference {
	if _, err := s.artifactReferenceRecord(ctx, ref.Target); errors.Is(err, gorm.ErrRecordNotFound) {
		ref.Error = models.ReferenceErrorDeleted
	}
	return ref
}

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
