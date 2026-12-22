// Package guide is a small read-only source used in an isolated product test.
package guide

import (
	"context"
	"errors"
	"strings"

	wire "github.com/cocofhu/grasp/internal/conversationwire"
	"github.com/cocofhu/grasp/kernel/registry"
	"github.com/cocofhu/grasp/plugins/reference/api"
)

const (
	kind    = "x_guide"
	target  = "onboarding"
	title   = "Workspace quick start"
	content = "Choose a project before starting a conversation."
)

func Install(*registry.Host) ([]api.Contribution, error) {
	source := api.Actions{
		SearchPage:       search,
		PrepareReference: prepare,
		ReadPage:         read,
		DisplayReference: describe,
	}
	return []api.Contribution{{Kind: kind, Entry: api.Entry{Lane: kind, Key: api.ScopedKey, Source: source}}}, nil
}

func search(_ context.Context, scope wire.ReferenceScope, query wire.ReferenceSearchQuery) (wire.SearchResult, error) {
	items := []map[string]string{}
	if scope.UserID != "" && strings.Contains(strings.ToLower(title), strings.ToLower(query.Query)) {
		items = append(items, map[string]string{"kind": kind, "target": target, "title": title, "subtitle": "Grasp"})
	}
	total := len(items)
	return wire.SearchResult{Lane: kind, Items: items, Total: &total}, nil
}

func prepare(_ context.Context, scope wire.ReferenceScope, input wire.ReferenceInput) (wire.Reference, error) {
	if input.Target != target || scope.UserID == "" {
		return wire.Reference{}, errors.New("unavailable guide")
	}
	return wire.Reference{Kind: kind, UserID: scope.UserID, Target: target, Title: title, Anchor: "v1"}, nil
}

func read(_ context.Context, req wire.ReferenceReadRequest) (wire.ConversationHistoryPage, error) {
	if req.Reference.Target != target || req.Reference.Anchor != "v1" || req.Reference.UserID == "" {
		return wire.ConversationHistoryPage{}, errors.New("unavailable guide version")
	}
	return wire.ConversationHistoryPage{Ref: req.Reference.ID, Summary: content, HistoryVersion: "v1", Messages: []wire.ConversationHistoryMessage{}}, nil
}

func describe(_ context.Context, req wire.ReferenceDisplayRequest) wire.ReferenceDisplay {
	return wire.ReferenceDisplay{Text: req.Reference.Title}
}
