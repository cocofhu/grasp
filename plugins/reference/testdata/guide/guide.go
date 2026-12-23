// Package guide is a small read-only source used in an isolated product test.
package guide

import (
	"context"
	"errors"
	"strings"

	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/reference/api"
)

const (
	kind    = "x_guide"
	target  = "onboarding"
	title   = "Workspace quick start"
	content = "Choose a project before starting a conversation."
)

type Inputs struct{}

func Install(Inputs) ([]api.Contribution, error) {
	source := api.Actions{
		SearchPage:       search,
		PrepareReference: prepare,
		ReadPage:         read,
		DisplayReference: describe,
	}
	return []api.Contribution{{Kind: kind, Entry: api.Entry{Lane: kind, Key: api.ScopedKey, Source: source}}}, nil
}

func search(_ context.Context, scope chatref.ReferenceScope, query chatref.ReferenceSearchQuery) (chatref.SearchResult, error) {
	items := []map[string]string{}
	if scope.UserID != "" && strings.Contains(strings.ToLower(title), strings.ToLower(query.Query)) {
		items = append(items, map[string]string{"kind": kind, "target": target, "title": title, "subtitle": "Grasp"})
	}
	total := len(items)
	return chatref.SearchResult{Lane: kind, Items: items, Total: &total}, nil
}

func prepare(_ context.Context, scope chatref.ReferenceScope, input chatref.ReferenceInput) (chatref.Reference, error) {
	if input.Target != target || scope.UserID == "" {
		return chatref.Reference{}, errors.New("unavailable guide")
	}
	return chatref.Reference{Kind: kind, UserID: scope.UserID, Target: target, Title: title, Anchor: "v1"}, nil
}

func read(_ context.Context, req chatref.ReferenceReadRequest) (message.ConversationHistoryPage, error) {
	if req.Reference.Target != target || req.Reference.Anchor != "v1" || req.Reference.UserID == "" {
		return message.ConversationHistoryPage{}, errors.New("unavailable guide version")
	}
	return message.ConversationHistoryPage{Ref: req.Reference.ID, Summary: content, HistoryVersion: "v1", Messages: []message.ConversationHistoryMessage{}}, nil
}

func describe(_ context.Context, req chatref.ReferenceDisplayRequest) chatref.ReferenceDisplay {
	return chatref.ReferenceDisplay{Text: req.Reference.Title}
}
