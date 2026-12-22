package api

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/conversationwire"
	"github.com/cocofhu/grasp/kernel/registry"
)

// GitHubReferenceAccess is the GitHub capability @ references read: the shared
// reference client, and the credential a session's sandbox would use for a
// repository. An empty token reads anonymously.
type GitHubReferenceAccess interface {
	References() GitHubReferences
	Token(repos []conversationwire.Repository, owner, repo string) string
}

// GitHubReferenceCapability is provided by the composition root before plugins load.
var GitHubReferenceCapability = registry.NewSlot[GitHubReferenceAccess]("github references")

// GitHubReferences reads the public GitHub service with the scope and
// credentials supplied by the calling use case.
type GitHubReferences interface {
	Exact(ctx context.Context, target GitHubTarget, token string) (GitHubItem, error)
	ExactDiscussion(ctx context.Context, target GitHubTarget, token string) (GitHubItem, error)
	Search(ctx context.Context, request GitHubSearchRequest, tokenOf GitHubTokenResolver) (GitHubSearchResult, error)
	SearchDiscussions(ctx context.Context, request GitHubSearchRequest, tokenOf GitHubTokenResolver) (GitHubSearchResult, error)
}

// GitHubTokenResolver supplies a repository credential lazily to the client.
type GitHubTokenResolver func(GitHubRepository) string

const GitHubDiscussionPath = "discussions"

var (
	githubName     = `[A-Za-z0-9_.-]+`
	githubURLRe    = regexp.MustCompile(`(?i)^https?://github\.com/(` + githubName + `)/(` + githubName + `)/(issues|pull|discussions)/(\d+)(?:$|[/?#])`)
	githubShortRe  = regexp.MustCompile(`^(?:(` + githubName + `)/(` + githubName + `))?#(\d+)$`)
	githubRemoteRe = regexp.MustCompile(`(?i)^(?:https?://github\.com/|git@github\.com:|ssh://git@github\.com/)(` + githubName + `)/(` + githubName + `?)(?:\.git)?/?$`)
)

type GitHubRepository struct {
	Owner, Repo string
}

type GitHubTarget struct {
	Owner, Repo string
	Number      int
}

func (t GitHubTarget) String() string { return fmt.Sprintf("%s/%s#%d", t.Owner, t.Repo, t.Number) }

func (t GitHubTarget) URL(kind conversationwire.ReferenceKind) string {
	segment := "issues"
	switch kind {
	case conversationwire.PullReference:
		segment = "pull"
	case conversationwire.DiscussionReference:
		segment = "discussions"
	} //exhaustive:ignore Only PRs and discussions override the default issues path.
	return fmt.Sprintf("https://github.com/%s/%s/%s/%d", t.Owner, t.Repo, segment, t.Number)
}

func GitHubURLSegment(text string) string {
	if m := githubURLRe.FindStringSubmatch(strings.TrimSpace(text)); m != nil {
		return strings.ToLower(m[3])
	}
	return ""
}

// ParseGitHubTarget accepts a URL, owner/repo#n, or #n when the session has
// exactly one GitHub repository to resolve it against.
func ParseGitHubTarget(text string, defaultRepo *GitHubRepository) (GitHubTarget, bool) {
	text = strings.TrimSpace(text)
	if m := githubURLRe.FindStringSubmatch(text); m != nil {
		n, err := strconv.Atoi(m[4])
		return GitHubTarget{Owner: m[1], Repo: m[2], Number: n}, err == nil && n > 0
	}
	m := githubShortRe.FindStringSubmatch(text)
	if m == nil {
		return GitHubTarget{}, false
	}
	n, err := strconv.Atoi(m[3])
	if err != nil || n <= 0 {
		return GitHubTarget{}, false
	}
	if m[1] != "" {
		return GitHubTarget{Owner: m[1], Repo: m[2], Number: n}, true
	}
	if defaultRepo == nil {
		return GitHubTarget{}, false
	}
	return GitHubTarget{Owner: defaultRepo.Owner, Repo: defaultRepo.Repo, Number: n}, true
}

// GitHubRepositories keeps github.com repositories only; other hosts belong
// to other providers.
func GitHubRepositories(repos []conversationwire.Repository) []GitHubRepository {
	var out []GitHubRepository
	for _, r := range repos {
		m := githubRemoteRe.FindStringSubmatch(strings.TrimSpace(r.RepoURL))
		if m == nil {
			continue
		}
		repo := GitHubRepository{Owner: m[1], Repo: strings.TrimSuffix(m[2], ".git")}
		dup := false
		for _, x := range out {
			dup = dup || (strings.EqualFold(x.Owner, repo.Owner) && strings.EqualFold(x.Repo, repo.Repo))
		}
		if !dup {
			out = append(out, repo)
		}
	}
	return out
}

// GitHubItem is one GitHub item as the picker shows it.
type GitHubItem struct {
	Kind      conversationwire.ReferenceKind  `json:"kind"`
	Target    string                          `json:"target"`
	Title     string                          `json:"title"`
	State     conversationwire.ReferenceState `json:"state"`
	URL       string                          `json:"url"`
	Comments  int                             `json:"comments"`
	UpdatedAt string                          `json:"updatedAt"`
	Repo      string                          `json:"repo"`
	Number    int                             `json:"number"`
}

// GitHubSearchRequest is one picker query against the session's repositories.
type GitHubSearchRequest struct {
	Query string
	Kinds []string
	State string
	Page  int
	Repos []GitHubRepository
}

type GitHubSearchResult struct {
	Items      []GitHubItem                      `json:"items"`
	Total      *int                              `json:"total"`
	NextPage   int                               `json:"nextPage,omitempty"`
	Incomplete bool                              `json:"incomplete,omitempty"`
	Source     string                            `json:"source"`
	Hint       conversationwire.ReferenceHint    `json:"hint,omitempty"`
	RateLimit  *conversationwire.GitHubRateLimit `json:"rateLimit,omitempty"`
	Counts     *conversationwire.GitHubCounts    `json:"counts,omitempty"`
}

// GitHubError is a GitHub failure. Code is the reason references store and the
// picker branches on; TextCode and Params are what the picker translates, and
// Msg is the English fallback logs keep.
type GitHubError struct {
	Code       conversationwire.GitHubError
	TextCode   apperr.Code
	Params     map[string]any
	Msg        string
	RetryAfter time.Duration
}

func (e *GitHubError) Error() string { return e.Msg }

func GitHubErrorCode(err error) conversationwire.GitHubError {
	var ge *GitHubError
	if errors.As(err, &ge) {
		return ge.Code
	}
	return conversationwire.GitHubNoError
}

// GitHubAccessDenied reports an access-check failure the credential explains;
// timeouts and rate limits leave the reference unchecked instead.
func GitHubAccessDenied(err error) bool {
	switch GitHubErrorCode(err) {
	case conversationwire.GitHubNotFound, conversationwire.GitHubUnauthorized, conversationwire.GitHubForbidden:
		return true
	} //exhaustive:ignore Only these GitHub errors classify the reference as denied.
	return false
}

// PickGitHubToken uses the first exact repository match, then the first
// host-wide github.com credential, for reference reads.
func PickGitHubToken(credentials []GitCredential, owner, repo string) string {
	hostToken := ""
	for _, c := range credentials {
		if c.Kind != CredentialGitHubHTTPS {
			continue
		}
		host, path := githubScope(c.Scope)
		if host != "github.com" {
			continue
		}
		if path == "" {
			if hostToken == "" {
				hostToken = c.Secret
			}
			continue
		}
		if strings.EqualFold(path, owner+"/"+repo) {
			return c.Secret
		}
	}
	return hostToken
}

func githubScope(scope string) (host, path string) {
	scope = strings.TrimSpace(scope)
	if scope == "" {
		return "github.com", ""
	}
	if !strings.Contains(scope, "://") {
		return strings.ToLower(scope), ""
	}
	u, err := url.Parse(scope)
	if err != nil {
		return "", ""
	}
	return strings.ToLower(u.Host), strings.TrimSuffix(strings.Trim(u.Path, "/"), ".git")
}
