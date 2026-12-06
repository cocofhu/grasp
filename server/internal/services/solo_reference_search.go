package services

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/models"
)

const soloReferencePageSize = 20

// ReferenceSearchQuery is one picker lane request. Kinds narrows the GitHub
// issue and PR lane. Discussions and artifacts have independent lanes.
type ReferenceSearchQuery struct {
	Lane  string
	Query string
	Kinds []string
	State string
	Page  int
}

// SoloReferenceItem is a session candidate. It never carries message text.
type SoloReferenceItem struct {
	Kind         string     `json:"kind"`
	Target       string     `json:"target"`
	Title        string     `json:"title"`
	Status       string     `json:"status"`
	LastActiveAt *time.Time `json:"lastActiveAt,omitempty"`
}

// ReferenceSearchError is a lane's failure, shown inside that lane only:
// code, message and params read like an API error, and reason is the GitHub
// failure the picker branches on.
type ReferenceSearchError struct {
	Code         string         `json:"code"`
	Message      string         `json:"message"`
	Params       map[string]any `json:"params,omitempty"`
	Reason       string         `json:"reason"`
	RetryAfterMs int64          `json:"retryAfterMs,omitempty"`
}

// Search hints the picker shows when a lane cannot search; the web app
// translates them.
const (
	referenceHintNoRepo               = "no_repo"
	referenceHintQueryTooShort        = "query_too_short"
	referenceHintDiscussionCredential = "discussion_credential"
	referenceHintDiscussionNoRepo     = "discussion_no_repo"
)

// ReferenceSearchResult holds exactly one lane.
type ReferenceSearchResult struct {
	Lane       string                `json:"lane"`
	Items      any                   `json:"items"`
	Total      *int                  `json:"total,omitempty"`
	NextPage   int                   `json:"nextPage,omitempty"`
	Incomplete bool                  `json:"incomplete,omitempty"`
	Source     string                `json:"source,omitempty"`
	Hint       string                `json:"hint,omitempty"`
	RateLimit  *githubRateLimit      `json:"rateLimit,omitempty"`
	Counts     *githubCounts         `json:"counts,omitempty"`
	Error      *ReferenceSearchError `json:"error,omitempty"`
}

// SearchReferences lists @ candidates for session id. Sessions are the
// user's own, matched by title only; GitHub stays on the session's repos
// except for exact targets.
func (s *SoloService) SearchReferences(ctx context.Context, id, user string, q ReferenceSearchQuery) (ReferenceSearchResult, error) {
	row, err := s.Require(id, user)
	if err != nil {
		return ReferenceSearchResult{}, err
	}
	return s.searchReferences(ctx, row, q)
}

// SearchLaunchReferences lists candidates before a session exists: GitHub
// searches the repositories picked for the launch, with the chosen agent's
// credential.
func (s *SoloService) SearchLaunchReferences(ctx context.Context, user, agentName string, projectIDs []string, q ReferenceSearchQuery) (ReferenceSearchResult, error) {
	choices := make([]SoloRepoChoice, 0, len(projectIDs))
	for _, id := range projectIDs {
		if id = strings.TrimSpace(id); id != "" {
			choices = append(choices, SoloRepoChoice{ProjectID: id})
		}
	}
	repos, err := s.projects.Snapshot(choices)
	if err != nil {
		return ReferenceSearchResult{}, err
	}
	return s.searchReferences(ctx, &models.SoloSession{UserID: user, AgentName: strings.TrimSpace(agentName), Repos: repos}, q)
}

func (s *SoloService) searchReferences(ctx context.Context, row *models.SoloSession, q ReferenceSearchQuery) (ReferenceSearchResult, error) {
	switch q.Lane {
	case "solo":
		return s.searchSoloReferences(row, q)
	case "github", "discussion":
		return s.searchGitHubReferences(ctx, row, q), nil
	case "artifact":
		return (&ArtifactService{db: s.db}).searchArtifactReferences(ctx, q)
	case "credential":
		return s.searchCredentialReferences(row, q)
	}
	return ReferenceSearchResult{}, soloErrParams(http.StatusBadRequest, apperr.ReferenceLaneInvalid, "unsupported reference search lane %q",
		map[string]any{"lane": q.Lane}, q.Lane)
}

func (s *SoloService) searchSoloReferences(row *models.SoloSession, q ReferenceSearchQuery) (ReferenceSearchResult, error) {
	page := max(q.Page, 1)
	db := s.db.Model(&models.SoloSession{}).Select("id", "title", "status", "last_active_at").
		Where("user_id = ? AND id <> ?", row.UserID, row.ID)
	if term := strings.TrimSpace(q.Query); term != "" {
		match := "title LIKE ? ESCAPE ?"
		if db.Name() == "postgres" {
			match = `title COLLATE "C" ILIKE ? ESCAPE ?`
		}
		db = db.Where(match, "%"+escapeLikePattern(term)+"%", `\`)
	}
	var rows []models.SoloSession
	if err := db.Order("COALESCE(last_active_at, updated_at) desc, id desc").
		Offset((page - 1) * soloReferencePageSize).Limit(soloReferencePageSize + 1).Find(&rows).Error; err != nil {
		return ReferenceSearchResult{}, err
	}
	res := ReferenceSearchResult{Lane: "solo", Source: "search"}
	if len(rows) > soloReferencePageSize {
		rows = rows[:soloReferencePageSize]
		res.NextPage = page + 1
	}
	items := make([]SoloReferenceItem, 0, len(rows))
	for _, r := range rows {
		items = append(items, SoloReferenceItem{Kind: models.ReferenceKindSolo, Target: r.ID, Title: r.Title, Status: r.Status, LastActiveAt: r.LastActiveAt})
	}
	res.Items = items
	return res, nil
}

func (s *SoloService) searchGitHubReferences(ctx context.Context, row *models.SoloSession, q ReferenceSearchQuery) ReferenceSearchResult {
	tokens := map[githubRepo]string{}
	tokenOf := func(r githubRepo) string {
		if t, ok := tokens[r]; ok {
			return t
		}
		t := s.githubToken(row, r.Owner, r.Repo)
		tokens[r] = t
		return t
	}
	req := githubSearchRequest{
		Query: q.Query, Kinds: q.Kinds, State: q.State, Page: q.Page, Repos: sessionGitHubRepos(row.Repos), TokenOf: tokenOf,
	}
	client := s.githubClient()
	search := client.Search
	if q.Lane == "discussion" {
		search = client.searchDiscussions
	}
	found, err := search(ctx, req)
	if err != nil {
		failure := &ReferenceSearchError{Code: apperr.GitHubFailed, Message: err.Error(), Reason: githubErrUpstream}
		if ge, ok := err.(*githubError); ok {
			failure.Code, failure.Params, failure.Reason, failure.RetryAfterMs = ge.TextCode, ge.Params, ge.Code, ge.RetryAfter.Milliseconds()
		}
		return ReferenceSearchResult{Lane: q.Lane, Items: []githubItem{}, Error: failure}
	}
	return ReferenceSearchResult{Lane: q.Lane, Items: found.Items, Total: found.Total, NextPage: found.NextPage, Incomplete: found.Incomplete,
		Source: found.Source, Hint: found.Hint, RateLimit: found.RateLimit, Counts: found.Counts}
}
