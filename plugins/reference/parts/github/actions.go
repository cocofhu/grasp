package github

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"net/http"

	"github.com/rs/zerolog/log"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/kernel/i18n"
	hostingapi "github.com/cocofhu/grasp/plugins/code-hosting/api"
	"github.com/cocofhu/grasp/plugins/code-hosting/api/gitref"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/reference/api"
	referencecodes "github.com/cocofhu/grasp/plugins/reference/api/errcodes"
	referencemsg "github.com/cocofhu/grasp/plugins/reference/messages"
	"github.com/cocofhu/grasp/plugins/reference/parts/github/source"
)

type referenceAccess struct {
	client *githubRefClient
	Token  hostingapi.GitHubReferenceAccess
}

func githubActions(github referenceAccess, kind chatref.ReferenceKind) api.Actions {
	discussion := GitHubPresentationFor(kind).Discussion
	return api.Actions{
		SearchPage: func(ctx context.Context, scope chatref.ReferenceScope, q chatref.ReferenceSearchQuery) (chatref.SearchResult, error) {
			return searchGitHub(ctx, github, scope, q, discussion), nil
		},
		PrepareReference: func(ctx context.Context, scope chatref.ReferenceScope, in chatref.ReferenceInput) (chatref.Reference, error) {
			return prepareGitHub(ctx, github, scope, kind, in.Target, discussion)
		},
		// The Agent reads GitHub items itself; read_reference answers with the commands.
		ReadPage: func(_ context.Context, req chatref.ReferenceReadRequest) (message.ConversationHistoryPage, error) {
			return message.ConversationHistoryPage{Messages: []message.ConversationHistoryMessage{}},
				&chatref.ReferenceHintError{Hint: GitHubHint(req.Page.Language, req.Reference)}
		},
		DisplayReference: func(_ context.Context, req chatref.ReferenceDisplayRequest) chatref.ReferenceDisplay {
			ref, l := req.Reference, req.Language
			if req.Index {
				return chatref.ReferenceDisplay{Text: i18n.Text(l, referencemsg.ReferenceIndexGitHub,
					i18n.Args{"Target": ref.Target, "URL": ref.URL, "Commands": GitHubCommands(l, ref)})}
			}
			return chatref.ReferenceDisplay{Text: renderGitHubReference(l, ref)}
		},
	}
}

func searchGitHub(ctx context.Context, github referenceAccess, scope chatref.ReferenceScope, q chatref.ReferenceSearchQuery, discussion bool) chatref.SearchResult {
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
	client := github.client
	search := client.Search
	if discussion {
		search = client.SearchDiscussions
	}
	found, err := search(ctx, req, tokenOf)
	if err != nil {
		failure := &chatref.SearchError{Reason: gitref.GitHubUpstream}
		code := referencecodes.GitHubFailed
		var params map[string]any
		if ge, ok := err.(*hostingapi.GitHubError); ok {
			code, params, failure.Reason, failure.RetryAfterMs = ge.TextCode, ge.Params, ge.Code, ge.RetryAfter.Milliseconds()
		}
		failure.Response = apperr.New(http.StatusOK, code, err.Error(), params).Response(i18n.EN)
		return chatref.SearchResult{Lane: string(q.Lane), Items: []hostingapi.GitHubItem{}, Error: failure}
	}
	return chatref.SearchResult{Lane: string(q.Lane), Items: found.Items, Total: found.Total, NextPage: found.NextPage, Incomplete: found.Incomplete,
		Source: found.Source, Hint: found.Hint, RateLimit: found.RateLimit, Counts: found.Counts}
}

func prepareGitHub(ctx context.Context, github referenceAccess, scope chatref.ReferenceScope, kind chatref.ReferenceKind, target string, discussion bool) (chatref.Reference, error) {
	t, ok := hostingapi.ParseGitHubTarget(target, nil)
	segment := hostingapi.GitHubURLSegment(target)
	if !ok || (segment != "" && (segment == hostingapi.GitHubDiscussionPath) != discussion) {
		return chatref.Reference{}, apperr.New(http.StatusBadRequest, referencecodes.ReferenceGitHubInvalid,
			fmt.Sprintf("unrecognized GitHub reference %q", target), map[string]any{"target": target})
	}
	ref := chatref.Reference{Kind: kind, Target: t.String(), Title: t.String(), URL: t.URL(gitref.ReferenceKind(kind)), Access: chatref.ReferenceAccessUnchecked}
	token := github.Token(scope.Repos, t.Owner, t.Repo)
	lookup := github.client.Exact
	if discussion {
		if token == "" {
			return ref, nil
		}
		lookup = github.client.ExactDiscussion
	}
	item, err := lookup(ctx, t, token)
	switch {
	case err == nil:
		ref.Kind, ref.Title, ref.State, ref.URL, ref.Access = chatref.ReferenceKind(item.Kind), item.Title, item.State, item.URL, chatref.ReferenceAccessOK
	case hostingapi.GitHubAccessDenied(err):
		ref.Access, ref.Error = chatref.ReferenceAccessDenied, string(hostingapi.GitHubErrorCode(err))
	default:
		log.Debug().Err(err).Str("target", ref.Target).Msg("github reference access check skipped")
	}
	return ref, nil
}

func renderGitHubReference(l i18n.Tag, ref chatref.Reference) string {
	presentation := GitHubPresentationFor(ref.Kind)
	label := presentation.Label
	commands := GitHubCommands(l, ref)
	if ref.Access == chatref.ReferenceAccessDenied {
		warning := i18n.Text(l, referencemsg.ReferenceGitHubDenied, i18n.Args{"Label": label, "Target": ref.Target, "Error": githubDeniedReason(l, ref.Error)})
		if presentation.Discussion {
			return warning + i18n.Text(l, referencemsg.ReferenceGitHubTryPublic, i18n.Args{"Commands": commands})
		}
		return warning
	}
	return i18n.Text(l, referencemsg.ReferenceGitHubEntry, i18n.Args{"Label": label, "Target": ref.Target, "Title": ref.Title, "URL": ref.URL, "Commands": commands})
}

// githubDeniedReason renders the denial code a reference stores. References
// pinned before codes were stored keep their message, which passes through.
func githubDeniedReason(l i18n.Tag, reason string) string {
	switch reason {
	case string(gitref.GitHubNotFound):
		return i18n.Text(l, referencemsg.ReferenceGitHubReasonNotFound, nil)
	case string(gitref.GitHubUnauthorized):
		return i18n.Text(l, referencemsg.ReferenceGitHubReasonUnauthorized, nil)
	case string(gitref.GitHubForbidden):
		return i18n.Text(l, referencemsg.ReferenceGitHubReasonForbidden, nil)
	default:
		return reason
	}
}

//go:embed locales
var files embed.FS

var readHelp = i18n.MustLoad(files).Key("read_help")

type Project interface {
	RepositoryAccess() hostingapi.RepositoryAccess
}

type Inputs struct {
	Endpoint hostingapi.GitHubEndpoint
	Project  Project `cap:"agent-loop.project"`
}

func Install(in Inputs) ([]api.Contribution, error) {
	if in.Project == nil || in.Endpoint.BaseURL == "" {
		return nil, errors.New("missing GitHub endpoint or credential resolver")
	}
	token := hostingapi.GitHubReferences(in.Project.RepositoryAccess())
	if token == nil {
		return nil, errors.New("missing GitHub credential resolver")
	}
	client := referenceAccess{client: NewReferenceClient(in.Endpoint.BaseURL, in.Endpoint.Client), Token: token}
	return []api.Contribution{{Help: readHelp, Kind: chatref.ReferenceKindGitHubIssue, Entry: source.IssueOrPull(githubActions(client, chatref.ReferenceKindGitHubIssue))},
		{Kind: chatref.ReferenceKindGitHubPR, Entry: source.IssueOrPull(githubActions(client, chatref.ReferenceKindGitHubPR))},
		{Kind: chatref.ReferenceKindGitHubDiscussion, Entry: source.Discussion(githubActions(client, chatref.ReferenceKindGitHubDiscussion))},
	}, nil
}
