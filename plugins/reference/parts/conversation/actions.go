package conversation

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/conversationwire"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/prompts"
	"github.com/cocofhu/grasp/kernel/registry"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/reference/api"
	"github.com/cocofhu/grasp/plugins/reference/parts/conversation/source"
)

// referenceSummaryBudget bounds a pinned session's brief in the reference block, in runes.
const referenceSummaryBudget = 2000

// snapshotUnavailable marks a pinned session whose snapshot could not be read.
const snapshotUnavailable = "snapshot_unavailable"

// conversationActions implements Conversation references on top of the Conversation records
// and conversation history capabilities.
func conversationActions(sessions conversationapi.ReferenceIndex, history conversationapi.ReferenceReader) api.Actions {
	return api.Actions{
		SearchPage: func(ctx context.Context, scope conversationwire.ReferenceScope, q conversationwire.ReferenceSearchQuery) (conversationwire.SearchResult, error) {
			return searchSessions(ctx, sessions, scope, q)
		},
		PrepareReference: func(ctx context.Context, scope conversationwire.ReferenceScope, in conversationwire.ReferenceInput) (conversationwire.Reference, error) {
			return prepareSession(ctx, sessions, scope, in.Target)
		},
		ReadPage: func(ctx context.Context, req conversationwire.ReferenceReadRequest) (conversationwire.ConversationHistoryPage, error) {
			return history.ReadConversationReference(ctx, req.SessionID, req.Reference, req.Page)
		},
		DisplayReference: func(_ context.Context, req conversationwire.ReferenceDisplayRequest) conversationwire.ReferenceDisplay {
			return conversationwire.ReferenceDisplay{Text: renderSession(req.Language, req.Reference, history)}
		},
		PinReference: func(ctx context.Context, scope conversationwire.ReferenceScope, ref conversationwire.Reference) conversationwire.Reference {
			return pinSession(ctx, sessions, scope, ref)
		},
	}
}

func searchSessions(ctx context.Context, sessions conversationapi.ReferenceIndex, scope conversationwire.ReferenceScope, q conversationwire.ReferenceSearchQuery) (conversationwire.SearchResult, error) {
	page := max(q.Page, 1)
	rows, err := sessions.ReferenceCandidates(ctx, scope.UserID, scope.SessionID, q.Query, page)
	if err != nil {
		return conversationwire.SearchResult{}, err
	}
	res := conversationwire.SearchResult{Lane: string(conversationwire.ConversationLane), Source: string(conversationwire.ReferenceSearchSourceSearch)}
	if len(rows) > conversationapi.ReferencePageSize {
		rows = rows[:conversationapi.ReferencePageSize]
		res.NextPage = page + 1
	}
	items := make([]conversationwire.ConversationCandidate, 0, len(rows))
	for _, r := range rows {
		items = append(items, conversationwire.ConversationCandidate{Kind: conversationwire.ConversationReference, Target: r.ID, Title: r.Title, Status: r.Status, LastActiveAt: r.LastActiveAt})
	}
	res.Items = items
	return res, nil
}

func prepareSession(ctx context.Context, sessions conversationapi.ReferenceIndex, scope conversationwire.ReferenceScope, target string) (conversationwire.Reference, error) {
	if target == scope.SessionID {
		return conversationwire.Reference{}, apperr.New(http.StatusBadRequest, apperr.SelfReference, "a session cannot reference itself", nil)
	}
	if target != "" {
		// Another user's session answers exactly like a missing one.
		if other, err := sessions.ReferenceTarget(ctx, scope.UserID, target); err == nil {
			return conversationwire.Reference{Kind: conversationwire.ConversationReference, Target: other.ID, Title: other.Title}, nil
		}
	}
	return conversationwire.Reference{}, apperr.New(http.StatusNotFound, apperr.ReferenceSessionNotFound, "referenced session not found", nil)
}

func pinSession(ctx context.Context, sessions conversationapi.ReferenceIndex, scope conversationwire.ReferenceScope, ref conversationwire.Reference) conversationwire.Reference {
	other, err := sessions.ReferenceTarget(ctx, scope.UserID, ref.Target)
	if err != nil {
		ref.Error = conversationwire.ReferenceErrorDeleted
		return ref
	}
	ref.Title = other.Title
	anchor, count, err := sessions.PinnedReferenceAnchor(ctx, other.ID)
	if err != nil {
		ref.Error = snapshotUnavailable
		return ref
	}
	ref.Anchor = anchor
	if anchor != "" {
		ref.Messages = count
	}
	return ref
}

func renderSession(l lang.Tag, ref conversationwire.Reference, history conversationapi.ReferenceReader) string {
	entry := prompts.Args{"ID": ref.ID, "Title": ref.Title}
	switch ref.Error {
	case "":
	case conversationwire.ReferenceErrorDeleted:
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
	summary := strings.TrimSpace(history.ConversationReferenceSummary(l, ref, referenceSummaryBudget))
	if runes := []rune(summary); len(runes) > referenceSummaryBudget {
		summary = string(runes[:referenceSummaryBudget]) + prompts.Text(l, prompts.ReferenceSessionTruncated, nil)
	}
	if summary != "" {
		b.WriteString("  " + strings.ReplaceAll(summary, "\n", "\n  ") + "\n")
	}
	b.WriteString(prompts.Text(l, prompts.ReferenceSessionFull, prompts.Args{"Ref": strconv.Quote(ref.ID)}))
	return b.String()
}

func Install(h *registry.Host) ([]api.Contribution, error) {
	sessions, ok := conversationapi.References.Get(h)
	if !ok || sessions == nil {
		return nil, errors.New("missing conversation index")
	}
	history, ok := conversationapi.ReferenceHistory.Get(h)
	if !ok || history == nil {
		return nil, errors.New("missing conversation history")
	}
	return []api.Contribution{{Kind: conversationwire.ConversationReference, Entry: source.New(conversationActions(sessions, history))}}, nil
}
