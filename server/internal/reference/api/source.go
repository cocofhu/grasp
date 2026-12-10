package api

import (
	"context"

	"github.com/cocofhu/grasp/internal/conversationwire"
	"github.com/cocofhu/grasp/internal/lang"
)

// Scope carries the sender and repository snapshot of the calling surface.
type Scope struct {
	SessionID string
	UserID    string
	AgentName string
	Repos     []conversationwire.Repository
}

type SearchQuery struct {
	Lane  conversationwire.SearchLane
	Query string
	Kinds []string
	State string
	Page  int
}

type ReadRequest struct {
	RunID     string
	Reference conversationwire.Reference
	Page      conversationwire.ConversationHistoryRequest
}

type DisplayRequest struct {
	Language  lang.Tag
	Reference conversationwire.Reference
	Index     bool
}

type Display struct {
	Text        string
	GitHubGuide bool
}

// Source implements one reference kind. The caller validates the surrounding
// session or workflow scope before asking a source for data.
type Source interface {
	Search(ctx context.Context, scope Scope, query SearchQuery) (conversationwire.SearchResult, error)
	Prepare(ctx context.Context, scope Scope, input ReferenceInput) (conversationwire.Reference, error)
	Read(ctx context.Context, req ReadRequest) (conversationwire.ConversationHistoryPage, error)
	Describe(ctx context.Context, req DisplayRequest) Display
	Pin(ctx context.Context, scope Scope, ref conversationwire.Reference) conversationwire.Reference
}

// Actions binds a source to the existing data owners at assembly.
type Actions struct {
	SearchPage       func(context.Context, Scope, SearchQuery) (conversationwire.SearchResult, error)
	PrepareReference func(context.Context, Scope, ReferenceInput) (conversationwire.Reference, error)
	ReadPage         func(context.Context, ReadRequest) (conversationwire.ConversationHistoryPage, error)
	DisplayReference func(context.Context, DisplayRequest) Display
	PinReference     func(context.Context, Scope, conversationwire.Reference) conversationwire.Reference
}

func (a Actions) Search(ctx context.Context, scope Scope, query SearchQuery) (conversationwire.SearchResult, error) {
	return a.SearchPage(ctx, scope, query)
}

func (a Actions) Prepare(ctx context.Context, scope Scope, input ReferenceInput) (conversationwire.Reference, error) {
	return a.PrepareReference(ctx, scope, input)
}

func (a Actions) Read(ctx context.Context, req ReadRequest) (conversationwire.ConversationHistoryPage, error) {
	return a.ReadPage(ctx, req)
}

func (a Actions) Describe(ctx context.Context, req DisplayRequest) Display {
	return a.DisplayReference(ctx, req)
}

func (a Actions) Pin(ctx context.Context, scope Scope, ref conversationwire.Reference) conversationwire.Reference {
	if a.PinReference == nil {
		return ref
	}
	return a.PinReference(ctx, scope, ref)
}
