package conversation

import (
	"context"
	"embed"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"gorm.io/gorm"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/kernel/i18n"
	"github.com/cocofhu/grasp/plugins/code-hosting/api/gitref"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
	"github.com/cocofhu/grasp/plugins/reference/api"
	referencecodes "github.com/cocofhu/grasp/plugins/reference/api/errcodes"
	referencemsg "github.com/cocofhu/grasp/plugins/reference/messages"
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
		SearchPage: func(ctx context.Context, scope chatref.ReferenceScope, q chatref.ReferenceSearchQuery) (chatref.SearchResult, error) {
			return searchSessions(ctx, sessions, scope, q)
		},
		PrepareReference: func(ctx context.Context, scope chatref.ReferenceScope, in chatref.ReferenceInput) (chatref.Reference, error) {
			return prepareSession(ctx, sessions, scope, in.Target)
		},
		ReadPage: func(ctx context.Context, req chatref.ReferenceReadRequest) (message.ConversationHistoryPage, error) {
			return history.ReadConversationReference(ctx, req.SessionID, req.Reference, req.Page)
		},
		DisplayReference: func(_ context.Context, req chatref.ReferenceDisplayRequest) chatref.ReferenceDisplay {
			return chatref.ReferenceDisplay{Text: renderSession(req.Language, req.Reference, history)}
		},
		PinReference: func(ctx context.Context, scope chatref.ReferenceScope, ref chatref.Reference) chatref.Reference {
			return pinSession(ctx, sessions, scope, ref)
		},
	}
}

func searchSessions(ctx context.Context, sessions conversationapi.ReferenceIndex, scope chatref.ReferenceScope, q chatref.ReferenceSearchQuery) (chatref.SearchResult, error) {
	page := max(q.Page, 1)
	rows, err := sessions.ReferenceCandidates(ctx, scope.UserID, scope.SessionID, q.Query, page, q.Targets...)
	if err != nil {
		return chatref.SearchResult{}, err
	}
	res := chatref.SearchResult{Lane: string(chatref.SearchLaneConversation), Source: string(gitref.ReferenceSearchSourceSearch)}
	if len(rows) > conversationapi.ReferencePageSize {
		rows = rows[:conversationapi.ReferencePageSize]
		res.NextPage = page + 1
	}
	items := make([]chatref.ConversationCandidate, 0, len(rows))
	for _, r := range rows {
		items = append(items, chatref.ConversationCandidate{Kind: chatref.ReferenceKindConversation, Target: r.ID, Title: r.Title, Status: r.Status, LastActiveAt: r.LastActiveAt})
	}
	res.Items = items
	return res, nil
}

func prepareSession(ctx context.Context, sessions conversationapi.ReferenceIndex, scope chatref.ReferenceScope, target string) (chatref.Reference, error) {
	if target == scope.SessionID {
		return chatref.Reference{}, apperr.New(http.StatusBadRequest, referencecodes.SelfReference, "a session cannot reference itself", nil)
	}
	if target != "" {
		// Another user's session answers exactly like a missing one.
		if other, err := sessions.ReferenceTarget(ctx, scope.UserID, target); err == nil {
			return chatref.Reference{Kind: chatref.ReferenceKindConversation, Target: other.ID, Title: other.Title}, nil
		} else if !errors.Is(err, conversationapi.ErrReferenceTargetNotFound) {
			return chatref.Reference{}, apperr.Wrap(err, http.StatusServiceUnavailable, apperr.APIServiceUnavailable, "could not load the referenced session", nil)
		}
	}
	return chatref.Reference{}, apperr.New(http.StatusNotFound, referencecodes.ReferenceSessionNotFound, "referenced session not found", nil)
}

func pinSession(ctx context.Context, sessions conversationapi.ReferenceIndex, scope chatref.ReferenceScope, ref chatref.Reference) chatref.Reference {
	other, err := sessions.ReferenceTarget(ctx, scope.UserID, ref.Target)
	if err != nil {
		ref.Error = snapshotUnavailable
		if errors.Is(err, conversationapi.ErrReferenceTargetNotFound) {
			ref.Error = chatref.ReferenceErrorDeleted
		}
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

func sessionSummary(l i18n.Tag, ref chatref.Reference, history conversationapi.ReferenceReader) string {
	if ref.Anchor == "" {
		return i18n.Text(l, referencemsg.ReferenceSessionEmpty, nil)
	}
	instructions, ok := history.ReadReferenceInstructions(ref.Target, ref.Anchor)
	if !ok {
		return ""
	}
	return history.RenderInstructions(l, instructions, referenceSummaryBudget, ref.ID)
}

func renderSession(l i18n.Tag, ref chatref.Reference, history conversationapi.ReferenceReader) string {
	entry := i18n.Args{"ID": ref.ID, "Title": ref.Title}
	switch ref.Error {
	case "":
	case chatref.ReferenceErrorDeleted:
		return i18n.Text(l, referencemsg.ReferenceSessionDeleted, entry)
	default:
		return i18n.Text(l, referencemsg.ReferenceSessionUnavailable, entry)
	}
	var b strings.Builder
	entry["Messages"] = ref.Messages
	b.WriteString(i18n.Text(l, referencemsg.ReferenceSessionEntry, entry))
	if !ref.CreatedAt.IsZero() {
		b.WriteString(i18n.Text(l, referencemsg.ReferenceSessionSnapshot, i18n.Args{"At": ref.CreatedAt.Local().Format("2006-01-02 15:04")}))
	}
	b.WriteString(")\n")
	summary := strings.TrimSpace(sessionSummary(l, ref, history))
	if runes := []rune(summary); len(runes) > referenceSummaryBudget {
		summary = string(runes[:referenceSummaryBudget]) + i18n.Text(l, referencemsg.ReferenceSessionTruncated, nil)
	}
	if summary != "" {
		b.WriteString("  " + strings.ReplaceAll(summary, "\n", "\n  ") + "\n")
	}
	b.WriteString(i18n.Text(l, referencemsg.ReferenceSessionFull, i18n.Args{"Ref": strconv.Quote(ref.ID)}))
	return b.String()
}

//go:embed locales
var files embed.FS

var readHelp = i18n.MustLoad(files).Key("read_help")

type Project interface {
	ReferenceHistory() conversationapi.ReferenceReader
}

type Inputs struct {
	DB      *gorm.DB
	Project Project `cap:"agent-loop.project"`
}

func Install(in Inputs) ([]api.Contribution, error) {
	if in.Project == nil {
		return nil, errors.New("missing conversation project")
	}
	history := in.Project.ReferenceHistory()
	if in.DB == nil || history == nil {
		return nil, errors.New("missing conversation index or history")
	}
	return []api.Contribution{{Help: readHelp, Kind: chatref.ReferenceKindConversation, Entry: source.New(conversationActions(storage.ReferenceIndex(in.DB), history))}}, nil
}
