package api

import (
	"context"

	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
)

// Source providers see only the presentation part of the conversation contract.
type DisplayRequest = chatref.ReferenceDisplayRequest
type Display = chatref.ReferenceDisplay

const (
	LaneConversation = chatref.SearchLaneConversation
	LaneArtifact     = chatref.SearchLaneArtifact
	LaneGitHub       = chatref.SearchLaneGitHub
	LaneDiscussion   = chatref.SearchLaneDiscussion
	ErrorDeleted     = chatref.ReferenceErrorDeleted
)

// Source implements one reference kind. The caller validates the surrounding
// session scope before asking a source for data.
type Source interface {
	Search(ctx context.Context, scope chatref.ReferenceScope, query chatref.ReferenceSearchQuery) (chatref.SearchResult, error)
	Prepare(ctx context.Context, scope chatref.ReferenceScope, input chatref.ReferenceInput) (chatref.Reference, error)
	Read(ctx context.Context, req chatref.ReferenceReadRequest) (message.ConversationHistoryPage, error)
	Describe(ctx context.Context, req chatref.ReferenceDisplayRequest) chatref.ReferenceDisplay
	Pin(ctx context.Context, scope chatref.ReferenceScope, ref chatref.Reference) chatref.Reference
}

// Actions binds a source to the existing data owners at assembly.
type Actions struct {
	SearchPage       func(context.Context, chatref.ReferenceScope, chatref.ReferenceSearchQuery) (chatref.SearchResult, error)
	PrepareReference func(context.Context, chatref.ReferenceScope, chatref.ReferenceInput) (chatref.Reference, error)
	ReadPage         func(context.Context, chatref.ReferenceReadRequest) (message.ConversationHistoryPage, error)
	DisplayReference func(context.Context, chatref.ReferenceDisplayRequest) chatref.ReferenceDisplay
	PinReference     func(context.Context, chatref.ReferenceScope, chatref.Reference) chatref.Reference
}

func (a Actions) Search(ctx context.Context, scope chatref.ReferenceScope, query chatref.ReferenceSearchQuery) (chatref.SearchResult, error) {
	return a.SearchPage(ctx, scope, query)
}

func (a Actions) Prepare(ctx context.Context, scope chatref.ReferenceScope, input chatref.ReferenceInput) (chatref.Reference, error) {
	return a.PrepareReference(ctx, scope, input)
}

func (a Actions) Read(ctx context.Context, req chatref.ReferenceReadRequest) (message.ConversationHistoryPage, error) {
	return a.ReadPage(ctx, req)
}

func (a Actions) Describe(ctx context.Context, req chatref.ReferenceDisplayRequest) chatref.ReferenceDisplay {
	return a.DisplayReference(ctx, req)
}

func (a Actions) Pin(ctx context.Context, scope chatref.ReferenceScope, ref chatref.Reference) chatref.Reference {
	if a.PinReference == nil {
		return ref
	}
	return a.PinReference(ctx, scope, ref)
}
