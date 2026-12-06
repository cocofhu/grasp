package services

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"

	"github.com/rs/zerolog/log"
	"gorm.io/gorm"
)

const (
	// soloMaxReferences caps explicit @ references per turn.
	soloMaxReferences = 5
	// Prompt budgets for the reference block, in runes.
	referenceBlockBudget   = 8000
	referenceSummaryBudget = 2000
)

// ReferenceInput is what the client may send: the kind and a stable target.
// Titles, states and URLs are always resolved by the server.
type ReferenceInput struct {
	Kind   string `json:"kind"`
	Target string `json:"target"`
	// Revision pins an artifact reference to one stored version; 0 means the
	// current version. Other kinds ignore it.
	Revision int `json:"revision,omitempty"`
}

func newReferenceID() string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return "ref-" + hex.EncodeToString(b[:])
}

// prepareReferences validates explicit picks at send time. Solo targets must
// be other sessions of the same user; GitHub targets get one access check with
// the credential the sandbox would use. The snapshot is pinned later, when the
// turn begins.
func (s *SoloService) prepareReferences(ctx context.Context, row *models.SoloSession, inputs []ReferenceInput) ([]models.MessageReference, error) {
	if len(inputs) == 0 {
		return nil, nil
	}
	seen := map[string]bool{}
	out := make([]models.MessageReference, 0, len(inputs))
	for _, in := range inputs {
		kind, target := strings.TrimSpace(in.Kind), strings.TrimSpace(in.Target)
		var ref models.MessageReference
		var err error
		switch kind {
		case models.ReferenceKindSolo:
			ref, err = s.prepareSoloReference(row, target)
		case models.ReferenceKindGitHubIssue, models.ReferenceKindGitHubPR, models.ReferenceKindGitHubDiscussion:
			ref, err = s.prepareGitHubReference(ctx, row, kind, target)
		case models.ReferenceKindArtifact:
			ref, err = (&ArtifactService{db: s.db}).prepareArtifactReference(ctx, target, in.Revision)
		case models.ReferenceKindCredential:
			ref, err = s.prepareCredentialReference(row, target)
		default:
			return nil, soloErrParams(http.StatusBadRequest, apperr.ReferenceKindInvalid, "unsupported reference kind %q",
				map[string]any{"kind": kind}, kind)
		}
		if err != nil {
			return nil, err
		}
		key := ref.Kind + "|" + ref.Target
		if ref.Kind == models.ReferenceKindGitHubIssue || ref.Kind == models.ReferenceKindGitHubPR {
			key = "github|" + strings.ToLower(ref.Target)
		} else if ref.Kind == models.ReferenceKindGitHubDiscussion {
			key = strings.ToLower(key)
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		if len(out) == soloMaxReferences {
			return nil, soloErrParams(http.StatusBadRequest, apperr.ReferenceLimit, "a message can include at most %d references",
				map[string]any{"limit": soloMaxReferences}, soloMaxReferences)
		}
		ref.ID = newReferenceID()
		ref.CreatedAt = time.Now()
		out = append(out, ref)
	}
	return out, nil
}

func (s *SoloService) prepareSoloReference(row *models.SoloSession, target string) (models.MessageReference, error) {
	if target == row.ID {
		return models.MessageReference{}, soloErr(http.StatusBadRequest, apperr.SelfReference, "a session cannot reference itself")
	}
	var other models.SoloSession
	// Another user's session answers exactly like a missing one.
	if target == "" || s.db.Where("id = ? AND user_id = ?", target, row.UserID).First(&other).Error != nil {
		return models.MessageReference{}, soloErr(http.StatusNotFound, apperr.ReferenceSessionNotFound, "referenced session not found")
	}
	return models.MessageReference{Kind: models.ReferenceKindSolo, Target: other.ID, Title: other.Title}, nil
}

func (s *SoloService) prepareGitHubReference(ctx context.Context, row *models.SoloSession, kind, target string) (models.MessageReference, error) {
	t, ok := parseGitHubTarget(target, nil)
	segment := githubURLSegment(target)
	if !ok || (segment != "" && (segment == "discussions") != (kind == models.ReferenceKindGitHubDiscussion)) {
		return models.MessageReference{}, soloErrParams(http.StatusBadRequest, apperr.ReferenceGitHubInvalid,
			"unrecognized GitHub reference %q", map[string]any{"target": target}, target)
	}
	ref := models.MessageReference{Kind: kind, Target: t.String(), Title: t.String(), URL: t.URL(kind), Access: models.ReferenceAccessUnchecked}
	token := s.githubToken(row, t.Owner, t.Repo)
	lookup := s.githubClient().Exact
	if kind == models.ReferenceKindGitHubDiscussion {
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
		ref.Access, ref.Error = models.ReferenceAccessDenied, githubErrCode(err)
	default:
		log.Debug().Err(err).Str("target", ref.Target).Msg("github reference access check skipped")
	}
	return ref, nil
}

// pinReferences anchors Solo history when the turn begins, and preserves the
// artifact revision recorded at send time. A target deleted while queued is
// marked and the turn still runs.
func (s *SoloService) pinReferences(row *models.SoloSession, refs []models.MessageReference) []models.MessageReference {
	if len(refs) == 0 {
		return nil
	}
	out := append([]models.MessageReference(nil), refs...)
	for i := range out {
		ref := &out[i]
		if ref.Kind == models.ReferenceKindArtifact {
			if _, err := (&ArtifactService{db: s.db}).artifactReferenceRecord(context.Background(), ref.Target); errors.Is(err, gorm.ErrRecordNotFound) {
				ref.Error = models.ReferenceErrorDeleted
			}
			continue
		}
		if ref.Kind != models.ReferenceKindSolo {
			continue
		}
		var other models.SoloSession
		if s.db.Where("id = ? AND user_id = ?", ref.Target, row.UserID).First(&other).Error != nil {
			ref.Error = models.ReferenceErrorDeleted
			continue
		}
		ref.Title = other.Title
		var last models.SoloMessage
		err := s.db.Where("session_id = ?", other.ID).Order("created_at desc, id desc").First(&last).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			ref.Error = "snapshot_unavailable"
			continue
		}
		ref.Anchor = last.ID
		if last.ID != "" {
			var count int64
			s.db.Model(&models.SoloMessage{}).Where("session_id = ? AND (created_at < ? OR (created_at = ? AND id <= ?))", other.ID, last.CreatedAt, last.CreatedAt, last.ID).Count(&count)
			ref.Messages = int(count)
		}
	}
	return out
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
	for _, ref := range refs {
		var entry string
		switch ref.Kind {
		case models.ReferenceKindSolo:
			entry = s.renderSoloReference(l, ref)
		case models.ReferenceKindArtifact:
			entry = renderArtifactReference(l, ref)
		case models.ReferenceKindCredential:
			entry = s.renderCredentialReference(l, ref)
		default:
			hasIssueOrPR = hasIssueOrPR || ref.Kind != models.ReferenceKindGitHubDiscussion
			entry = renderGitHubReference(l, ref)
		}
		if len([]rune(b.String()))+len([]rune(entry)) > referenceBlockBudget {
			b.WriteString(prompts.Text(l, prompts.ReferenceBlockFull, prompts.Args{"ID": ref.ID}))
			continue
		}
		b.WriteString(entry)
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
func renderReferenceIndex(l lang.Tag, rows []models.SoloMessage) string {
	var lines []string
	for _, row := range rows {
		for _, ref := range row.References {
			switch ref.Kind {
			case models.ReferenceKindSolo:
				lines = append(lines, prompts.Text(l, prompts.ReferenceIndexSession, prompts.Args{"ID": ref.ID, "Title": ref.Title, "Tool": referenceReadTool(ref.ID)}))
			case models.ReferenceKindArtifact:
				lines = append(lines, strings.TrimSpace(renderArtifactReference(l, ref)))
			case models.ReferenceKindCredential:
				lines = append(lines, credentialReferenceIndexLine(l, ref))
			default:
				lines = append(lines, prompts.Text(l, prompts.ReferenceIndexGitHub, prompts.Args{"Target": ref.Target, "URL": ref.URL, "Commands": githubReferenceCommands(l, ref)}))
			}
		}
	}
	if len(lines) == 0 {
		return ""
	}
	return prompts.Text(l, prompts.ReferenceIndexHeader, nil) + strings.Join(lines, "\n") + "\n\n"
}
