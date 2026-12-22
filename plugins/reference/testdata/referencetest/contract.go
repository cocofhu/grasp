// Package referencetest verifies the contracts of registered reference sources.
package referencetest

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/conversationwire"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/plugins/reference/api"
)

func RunContractTests(t *testing.T, newProvider func(api.Actions) api.Entry) {
	t.Helper()
	ctx := t.Context()
	scope := conversationwire.ReferenceScope{SessionID: "current", UserID: "owner"}
	badInput := apperr.New(http.StatusBadRequest, apperr.ReferenceKindInvalid, "invalid reference", nil)
	denied := apperr.New(http.StatusNotFound, apperr.ReferenceSessionNotFound, "reference unavailable", nil)
	entry := newProvider(api.Actions{
		SearchPage: func(got context.Context, s conversationwire.ReferenceScope, q conversationwire.ReferenceSearchQuery) (conversationwire.SearchResult, error) {
			if got != ctx || s.SessionID != scope.SessionID || s.UserID != scope.UserID || q.Page != 3 {
				t.Error("source changed the search scope or options")
			}
			return conversationwire.SearchResult{Lane: string(q.Lane), Items: []string{"candidate"}, NextPage: 4}, nil
		},
		PrepareReference: func(_ context.Context, _ conversationwire.ReferenceScope, input conversationwire.ReferenceInput) (conversationwire.Reference, error) {
			if input.Target == "" {
				return conversationwire.Reference{}, badInput
			}
			return conversationwire.Reference{Target: input.Target, Title: "Candidate"}, nil
		},
		ReadPage: func(got context.Context, req conversationwire.ReferenceReadRequest) (conversationwire.ConversationHistoryPage, error) {
			if req.Reference.UserID != scope.UserID {
				return conversationwire.ConversationHistoryPage{}, denied
			}
			if got != ctx || req.Page.Cursor != "page-cursor" || req.Page.Limit != 3 {
				t.Error("source changed the read context or pagination")
			}
			return conversationwire.ConversationHistoryPage{Ref: req.Reference.ID, NextCursor: "next", HasMore: true}, nil
		},
		DisplayReference: func(_ context.Context, req conversationwire.ReferenceDisplayRequest) conversationwire.ReferenceDisplay {
			return conversationwire.ReferenceDisplay{Text: req.Reference.Title}
		},
	})
	page, err := entry.Source.Search(ctx, scope, conversationwire.ReferenceSearchQuery{Lane: entry.Lane, Page: 3})
	if err != nil || page.Lane != string(entry.Lane) || page.NextPage != 4 {
		t.Fatalf("source search = %+v, %v", page, err)
	}
	if items, ok := page.Items.([]string); !ok || len(items) != 1 || items[0] != "candidate" {
		t.Fatalf("source search candidates = %+v", page.Items)
	}
	_, err = entry.Source.Prepare(ctx, scope, conversationwire.ReferenceInput{})
	if !errors.Is(err, badInput) {
		t.Fatalf("source invalid target error = %v", err)
	}
	ref, err := entry.Source.Prepare(ctx, scope, conversationwire.ReferenceInput{Target: "target"})
	if err != nil || ref.Target != "target" || entry.Key(ref) == "" {
		t.Fatalf("source prepare = %+v, %v", ref, err)
	}
	ref.ID, ref.UserID, ref.Anchor = "ref-test", scope.UserID, "3"
	read := conversationwire.ReferenceReadRequest{Reference: ref, Page: conversationwire.ConversationHistoryRequest{Cursor: "page-cursor", Limit: 3}}
	got, err := entry.Source.Read(ctx, read)
	if err != nil || got.Ref != ref.ID || got.NextCursor != "next" || !got.HasMore {
		t.Fatalf("source page = %+v, %v", got, err)
	}
	read.Reference.UserID = "other"
	if _, err := entry.Source.Read(ctx, read); !errors.Is(err, denied) {
		t.Fatalf("source out-of-scope error = %v", err)
	}
	for _, l := range lang.Supported {
		for _, index := range []bool{false, true} {
			display := entry.Source.Describe(ctx, conversationwire.ReferenceDisplayRequest{Language: l, Reference: ref, Index: index})
			if display.Text == "" {
				t.Fatalf("source description for %s is empty", l)
			}
		}
	}
}
