package api

import (
	"context"

	"github.com/cocofhu/grasp/internal/conversationwire"
)

// Source implements one reference kind. The caller validates the surrounding
// session scope before asking a source for data.
type Source interface {
	Search(ctx context.Context, scope conversationwire.ReferenceScope, query conversationwire.ReferenceSearchQuery) (conversationwire.SearchResult, error)
	Prepare(ctx context.Context, scope conversationwire.ReferenceScope, input conversationwire.ReferenceInput) (conversationwire.Reference, error)
	Read(ctx context.Context, req conversationwire.ReferenceReadRequest) (conversationwire.ConversationHistoryPage, error)
	Describe(ctx context.Context, req conversationwire.ReferenceDisplayRequest) conversationwire.ReferenceDisplay
	Pin(ctx context.Context, scope conversationwire.ReferenceScope, ref conversationwire.Reference) conversationwire.Reference
}

// Actions binds a source to the existing data owners at assembly.
type Actions struct {
	SearchPage       func(context.Context, conversationwire.ReferenceScope, conversationwire.ReferenceSearchQuery) (conversationwire.SearchResult, error)
	PrepareReference func(context.Context, conversationwire.ReferenceScope, conversationwire.ReferenceInput) (conversationwire.Reference, error)
	ReadPage         func(context.Context, conversationwire.ReferenceReadRequest) (conversationwire.ConversationHistoryPage, error)
	DisplayReference func(context.Context, conversationwire.ReferenceDisplayRequest) conversationwire.ReferenceDisplay
	PinReference     func(context.Context, conversationwire.ReferenceScope, conversationwire.Reference) conversationwire.Reference
}

func (a Actions) Search(ctx context.Context, scope conversationwire.ReferenceScope, query conversationwire.ReferenceSearchQuery) (conversationwire.SearchResult, error) {
	return a.SearchPage(ctx, scope, query)
}

func (a Actions) Prepare(ctx context.Context, scope conversationwire.ReferenceScope, input conversationwire.ReferenceInput) (conversationwire.Reference, error) {
	return a.PrepareReference(ctx, scope, input)
}

func (a Actions) Read(ctx context.Context, req conversationwire.ReferenceReadRequest) (conversationwire.ConversationHistoryPage, error) {
	return a.ReadPage(ctx, req)
}

func (a Actions) Describe(ctx context.Context, req conversationwire.ReferenceDisplayRequest) conversationwire.ReferenceDisplay {
	return a.DisplayReference(ctx, req)
}

func (a Actions) Pin(ctx context.Context, scope conversationwire.ReferenceScope, ref conversationwire.Reference) conversationwire.Reference {
	if a.PinReference == nil {
		return ref
	}
	return a.PinReference(ctx, scope, ref)
}
