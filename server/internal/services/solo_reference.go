package services

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/cocofhu/grasp/internal/apperr"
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

// prepareReferences validates explicit picks at send time. Solo targets must
// be other sessions of the same user; GitHub targets get one access check with
// the credential the sandbox would use. The snapshot is pinned later, when the
// turn begins.
func (s *SoloService) prepareReferences(ctx context.Context, row *models.SoloSession, inputs []ReferenceInput) ([]models.MessageReference, error) {
	return s.references().Prepare(ctx, referenceScopeOf(row), inputs)
}

func (s *SoloService) prepareSoloReference(scope refapi.Scope, target string) (models.MessageReference, error) {
	if target == scope.SessionID {
		return models.MessageReference{}, soloErr(http.StatusBadRequest, apperr.SelfReference, "a session cannot reference itself")
	}
	var other models.SoloSession
	// Another user's session answers exactly like a missing one.
	if target == "" || s.db.Where("id = ? AND user_id = ?", target, scope.UserID).First(&other).Error != nil {
		return models.MessageReference{}, soloErr(http.StatusNotFound, apperr.ReferenceSessionNotFound, "referenced session not found")
	}
	return models.MessageReference{Kind: models.ReferenceKindSolo, Target: other.ID, Title: other.Title}, nil
}

func (s *SoloService) prepareGitHubReference(ctx context.Context, scope refapi.Scope, kind models.ReferenceKind, target string, discussion bool) (models.MessageReference, error) {
	t, ok := parseGitHubTarget(target, nil)
	segment := githubURLSegment(target)
	if !ok || (segment != "" && (segment == githubURLPartDiscussions) != discussion) {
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
		lookup = s.githubClient().exactDiscussion
	}
	item, err := lookup(ctx, t, token)
	switch {
	case err == nil:
		ref.Kind, ref.Title, ref.State, ref.URL, ref.Access = item.Kind, item.Title, item.State, item.URL, models.ReferenceAccessOK
	case isGitHubDenied(err):
		ref.Access, ref.Error = models.ReferenceAccessDenied, string(githubErrCode(err))
	default:
		log.Debug().Err(err).Str("target", ref.Target).Msg("github reference access check skipped")
	}
	return ref, nil
}

// pinReferences anchors Solo history when the turn begins, and preserves the
// artifact revision recorded at send time. A target deleted while queued is
// marked and the turn still runs.
func (s *SoloService) pinReferences(row *models.SoloSession, refs []models.MessageReference) []models.MessageReference {
	return s.references().Pin(context.Background(), referenceScopeOf(row), refs)
}

func (s *SoloService) pinArtifactReference(ctx context.Context, _ refapi.Scope, ref models.MessageReference) models.MessageReference {
	if _, err := s.artifactReferenceRecord(ctx, ref.Target); errors.Is(err, gorm.ErrRecordNotFound) {
		ref.Error = models.ReferenceErrorDeleted
	}
	return ref
}

func (s *SoloService) pinSoloReference(_ context.Context, scope refapi.Scope, ref models.MessageReference) models.MessageReference {
	var other models.SoloSession
	if s.db.Where("id = ? AND user_id = ?", ref.Target, scope.UserID).First(&other).Error != nil {
		ref.Error = models.ReferenceErrorDeleted
		return ref
	}
	ref.Title = other.Title
	var last models.SoloMessage
	err := s.db.Where("session_id = ?", other.ID).Order("created_at desc, id desc").First(&last).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		ref.Error = "snapshot_unavailable"
		return ref
	}
	ref.Anchor = last.ID
	if last.ID != "" {
		var count int64
		s.db.Model(&models.SoloMessage{}).Where("session_id = ? AND (created_at < ? OR (created_at = ? AND id <= ?))", other.ID, last.CreatedAt, last.CreatedAt, last.ID).Count(&count)
		ref.Messages = int(count)
	}
	return ref
}

// referenceSummary is the user-requirement brief of a pinned Solo reference.
func (s *SoloService) referenceSummary(l lang.Tag, ref models.MessageReference) string {
	if ref.Anchor == "" {
		return prompts.Text(l, prompts.ReferenceSessionEmpty, nil)
	}
	var anchor models.SoloMessage
	if s.db.Where("id = ?", ref.Anchor).First(&anchor).Error != nil {
		return ""
	}
	var rows []models.SoloMessage
	s.db.Where("session_id = ? AND role = ? AND (created_at < ? OR (created_at = ? AND id <= ?))", ref.Target, "user", anchor.CreatedAt, anchor.CreatedAt, anchor.ID).
		Order("created_at asc, id asc").Find(&rows)
	return renderUserInstructions(l, rows, referenceSummaryBudget, referenceReadTool(ref.ID))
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

// renderReferenceIndex lists references from earlier turns for a CLI that
// starts over, so it can keep reading them.
func (s *SoloService) renderReferenceIndex(l lang.Tag, rows []models.SoloMessage) string {
	var lines []string
	sources := s.references()
	ctx := context.Background()
	for _, row := range rows {
		for _, ref := range row.References {
			display := sources.Describe(ctx, refapi.DisplayRequest{Language: l, Reference: ref, Index: true})
			lines = append(lines, display.Text)
		}
	}
	if len(lines) == 0 {
		return ""
	}
	return prompts.Text(l, prompts.ReferenceIndexHeader, nil) + strings.Join(lines, "\n") + "\n\n"
}
