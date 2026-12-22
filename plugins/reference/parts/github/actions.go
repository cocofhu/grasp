package github

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/rs/zerolog/log"

	"github.com/cocofhu/grasp/internal/apperr"
	hostingapi "github.com/cocofhu/grasp/internal/codehosting/api"
	"github.com/cocofhu/grasp/internal/conversationwire"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/prompts"
	"github.com/cocofhu/grasp/kernel/registry"
	"github.com/cocofhu/grasp/plugins/reference/api"
	"github.com/cocofhu/grasp/plugins/reference/parts/github/source"
)

// githubActions implements one GitHub reference kind on top of the core GitHub capability.
func githubActions(github hostingapi.GitHubReferenceAccess, kind conversationwire.ReferenceKind) api.Actions {
	discussion := GitHubPresentationFor(kind).Discussion
	return api.Actions{
		SearchPage: func(ctx context.Context, scope conversationwire.ReferenceScope, q conversationwire.ReferenceSearchQuery) (conversationwire.SearchResult, error) {
			return searchGitHub(ctx, github, scope, q, discussion), nil
		},
		PrepareReference: func(ctx context.Context, scope conversationwire.ReferenceScope, in conversationwire.ReferenceInput) (conversationwire.Reference, error) {
			return prepareGitHub(ctx, github, scope, kind, in.Target, discussion)
		},
		// The Agent reads GitHub items itself; read_reference answers with the commands.
		ReadPage: func(_ context.Context, req conversationwire.ReferenceReadRequest) (conversationwire.ConversationHistoryPage, error) {
			return conversationwire.ConversationHistoryPage{Messages: []conversationwire.ConversationHistoryMessage{}},
				&conversationwire.ReferenceHintError{Hint: GitHubHint(req.Page.Language, req.Reference)}
		},
		DisplayReference: func(_ context.Context, req conversationwire.ReferenceDisplayRequest) conversationwire.ReferenceDisplay {
			ref, l := req.Reference, req.Language
			if req.Index {
				return conversationwire.ReferenceDisplay{Text: prompts.Text(l, prompts.ReferenceIndexGitHub,
					prompts.Args{"Target": ref.Target, "URL": ref.URL, "Commands": GitHubCommands(l, ref)})}
			}
			return conversationwire.ReferenceDisplay{Text: renderGitHubReference(l, ref)}
		},
	}
}

func searchGitHub(ctx context.Context, github hostingapi.GitHubReferenceAccess, scope conversationwire.ReferenceScope, q conversationwire.ReferenceSearchQuery, discussion bool) conversationwire.SearchResult {
	tokens := map[hostingapi.GitHubRepository]string{}
	tokenOf := func(r hostingapi.GitHubRepository) string {
		if t, ok := tokens[r]; ok {
			return t
		}
		t := github.Token(scope.Repos, r.Owner, r.Repo)
		tokens[r] = t
		return t
	}
	req := hostingapi.GitHubSearchRequest{
		Query: q.Query, Kinds: q.Kinds, State: q.State, Page: q.Page, Repos: hostingapi.GitHubRepositories(scope.Repos),
	}
	client := github.References()
	search := client.Search
	if discussion {
		search = client.SearchDiscussions
	}
	found, err := search(ctx, req, tokenOf)
	if err != nil {
		failure := &conversationwire.SearchError{Code: apperr.GitHubFailed, Message: err.Error(), Reason: conversationwire.GitHubUpstream}
		if ge, ok := err.(*hostingapi.GitHubError); ok {
			failure.Code, failure.Params, failure.Reason, failure.RetryAfterMs = ge.TextCode, ge.Params, ge.Code, ge.RetryAfter.Milliseconds()
		}
		return conversationwire.SearchResult{Lane: string(q.Lane), Items: []hostingapi.GitHubItem{}, Error: failure}
	}
	return conversationwire.SearchResult{Lane: string(q.Lane), Items: found.Items, Total: found.Total, NextPage: found.NextPage, Incomplete: found.Incomplete,
		Source: found.Source, Hint: found.Hint, RateLimit: found.RateLimit, Counts: found.Counts}
}

func prepareGitHub(ctx context.Context, github hostingapi.GitHubReferenceAccess, scope conversationwire.ReferenceScope, kind conversationwire.ReferenceKind, target string, discussion bool) (conversationwire.Reference, error) {
	t, ok := hostingapi.ParseGitHubTarget(target, nil)
	segment := hostingapi.GitHubURLSegment(target)
	if !ok || (segment != "" && (segment == hostingapi.GitHubDiscussionPath) != discussion) {
		return conversationwire.Reference{}, apperr.New(http.StatusBadRequest, apperr.ReferenceGitHubInvalid,
			fmt.Sprintf("unrecognized GitHub reference %q", target), map[string]any{"target": target})
	}
	ref := conversationwire.Reference{Kind: kind, Target: t.String(), Title: t.String(), URL: t.URL(kind), Access: conversationwire.ReferenceAccessUnchecked}
	token := github.Token(scope.Repos, t.Owner, t.Repo)
	lookup := github.References().Exact
	if discussion {
		if token == "" {
			return ref, nil
		}
		lookup = github.References().ExactDiscussion
	}
	item, err := lookup(ctx, t, token)
	switch {
	case err == nil:
		ref.Kind, ref.Title, ref.State, ref.URL, ref.Access = item.Kind, item.Title, item.State, item.URL, conversationwire.ReferenceAccessOK
	case hostingapi.GitHubAccessDenied(err):
		ref.Access, ref.Error = conversationwire.ReferenceAccessDenied, string(hostingapi.GitHubErrorCode(err))
	default:
		log.Debug().Err(err).Str("target", ref.Target).Msg("github reference access check skipped")
	}
	return ref, nil
}

func renderGitHubReference(l lang.Tag, ref conversationwire.Reference) string {
	presentation := GitHubPresentationFor(ref.Kind)
	label := presentation.Label
	commands := GitHubCommands(l, ref)
	if ref.Access == conversationwire.ReferenceAccessDenied {
		warning := prompts.Text(l, prompts.ReferenceGitHubDenied, prompts.Args{"Label": label, "Target": ref.Target, "Error": githubDeniedReason(l, ref.Error)})
		if presentation.Discussion {
			return warning + prompts.Text(l, prompts.ReferenceGitHubTryPublic, prompts.Args{"Commands": commands})
		}
		return warning
	}
	return prompts.Text(l, prompts.ReferenceGitHubEntry, prompts.Args{"Label": label, "Target": ref.Target, "Title": ref.Title, "URL": ref.URL, "Commands": commands})
}

// githubDeniedReason renders the denial code a reference stores. References
// pinned before codes were stored keep their message, which passes through.
func githubDeniedReason(l lang.Tag, reason string) string {
	switch reason {
	case string(conversationwire.GitHubNotFound):
		return prompts.Text(l, prompts.ReferenceGitHubReasonNotFound, nil)
	case string(conversationwire.GitHubUnauthorized):
		return prompts.Text(l, prompts.ReferenceGitHubReasonUnauthorized, nil)
	case string(conversationwire.GitHubForbidden):
		return prompts.Text(l, prompts.ReferenceGitHubReasonForbidden, nil)
	default:
		return reason
	}
}

func Install(h *registry.Host) ([]api.Contribution, error) {
	client, ok := hostingapi.GitHubReferenceCapability.Get(h)
	if !ok || client == nil {
		return nil, errors.New("missing GitHub client")
	}
	return []api.Contribution{{Kind: conversationwire.IssueReference, Entry: source.IssueOrPull(githubActions(client, conversationwire.IssueReference))},
		{Kind: conversationwire.PullReference, Entry: source.IssueOrPull(githubActions(client, conversationwire.PullReference))},
		{Kind: conversationwire.DiscussionReference, Entry: source.Discussion(githubActions(client, conversationwire.DiscussionReference))},
	}, nil
}
