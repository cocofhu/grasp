// Package referencetest verifies the contracts of registered reference sources.
package referencetest

import (
	"context"
	"errors"
	"net/http"
	"testing"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/kernel/i18n"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/reference/api"
	referencecodes "github.com/cocofhu/grasp/plugins/reference/api/errcodes"
)

func RunContractTests(t *testing.T, newProvider func(api.Actions) api.Entry) {
	t.Helper()
	ctx := t.Context()
	scope := chatref.ReferenceScope{SessionID: "current", UserID: "owner"}
	badInput := apperr.New(http.StatusBadRequest, referencecodes.ReferenceKindInvalid, "invalid reference", nil)
	denied := apperr.New(http.StatusNotFound, referencecodes.ReferenceSessionNotFound, "reference unavailable", nil)
	entry := newProvider(api.Actions{
		SearchPage: func(got context.Context, s chatref.ReferenceScope, q chatref.ReferenceSearchQuery) (chatref.SearchResult, error) {
			if got != ctx || s.SessionID != scope.SessionID || s.UserID != scope.UserID || q.Page != 3 {
				t.Error("source changed the search scope or options")
			}
			return chatref.SearchResult{Lane: string(q.Lane), Items: []string{"candidate"}, NextPage: 4}, nil
		},
		PrepareReference: func(_ context.Context, _ chatref.ReferenceScope, input chatref.ReferenceInput) (chatref.Reference, error) {
			if input.Target == "" {
				return chatref.Reference{}, badInput
			}
			return chatref.Reference{Target: input.Target, Title: "Candidate"}, nil
		},
		ReadPage: func(got context.Context, req chatref.ReferenceReadRequest) (message.ConversationHistoryPage, error) {
			if req.Reference.UserID != scope.UserID {
				return message.ConversationHistoryPage{}, denied
			}
			if got != ctx || req.Page.Cursor != "page-cursor" || req.Page.Limit != 3 {
				t.Error("source changed the read context or pagination")
			}
			return message.ConversationHistoryPage{Ref: req.Reference.ID, NextCursor: "next", HasMore: true}, nil
		},
		DisplayReference: func(_ context.Context, req chatref.ReferenceDisplayRequest) chatref.ReferenceDisplay {
			return chatref.ReferenceDisplay{Text: req.Reference.Title}
		},
	})
	page, err := entry.Source.Search(ctx, scope, chatref.ReferenceSearchQuery{Lane: entry.Lane, Page: 3})
	if err != nil || page.Lane != string(entry.Lane) || page.NextPage != 4 {
		t.Fatalf("source search = %+v, %v", page, err)
	}
	if items, ok := page.Items.([]string); !ok || len(items) != 1 || items[0] != "candidate" {
		t.Fatalf("source search candidates = %+v", page.Items)
	}
	_, err = entry.Source.Prepare(ctx, scope, chatref.ReferenceInput{})
	if !errors.Is(err, badInput) {
		t.Fatalf("source invalid target error = %v", err)
	}
	ref, err := entry.Source.Prepare(ctx, scope, chatref.ReferenceInput{Target: "target"})
	if err != nil || ref.Target != "target" || entry.Key(ref) == "" {
		t.Fatalf("source prepare = %+v, %v", ref, err)
	}
	ref.ID, ref.UserID, ref.Anchor = "ref-test", scope.UserID, "3"
	read := chatref.ReferenceReadRequest{Reference: ref, Page: message.ConversationHistoryRequest{Cursor: "page-cursor", Limit: 3}}
	got, err := entry.Source.Read(ctx, read)
	if err != nil || got.Ref != ref.ID || got.NextCursor != "next" || !got.HasMore {
		t.Fatalf("source page = %+v, %v", got, err)
	}
	read.Reference.UserID = "other"
	if _, err := entry.Source.Read(ctx, read); !errors.Is(err, denied) {
		t.Fatalf("source out-of-scope error = %v", err)
	}
	for _, l := range i18n.Supported {
		for _, index := range []bool{false, true} {
			display := entry.Source.Describe(ctx, chatref.ReferenceDisplayRequest{Language: l, Reference: ref, Index: index})
			if display.Text == "" {
				t.Fatalf("source description for %s is empty", l)
			}
		}
	}
}
