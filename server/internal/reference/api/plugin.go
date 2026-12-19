package api

import (
	"context"
	"fmt"
	"net/http"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/conversationwire"
	"github.com/cocofhu/grasp/internal/plugin"
	"github.com/cocofhu/grasp/internal/prompts"
)

// Module is the reference service used by core conversation endpoints.
type Module interface {
	Search(context.Context, Scope, SearchQuery) (SearchResult, error)
	Prepare(context.Context, Scope, []ReferenceInput) ([]Reference, error)
	Pin(context.Context, Scope, []Reference) []Reference
	Read(context.Context, ReadRequest) (HistoryPage, error)
	Describe(context.Context, DisplayRequest) Display
}

// Implementation holds the service assembled by the reference plugin from
// the registered capabilities of its data owners.
var Implementation = plugin.NewSlot[Module]("reference")

// Bind selects the registered service. Without the plugin, plain conversations
// keep working and reference requests report that the feature is unavailable.
func Bind(host *plugin.Host) Module {
	service, ok := Implementation.Get(host)
	if !ok || service == nil {
		return unavailable{}
	}
	return service
}

type unavailable struct{}

func (unavailable) Search(context.Context, Scope, SearchQuery) (SearchResult, error) {
	return SearchResult{}, unavailableError()
}

func (unavailable) Prepare(_ context.Context, _ Scope, inputs []ReferenceInput) ([]Reference, error) {
	if len(inputs) == 0 {
		return nil, nil
	}
	return nil, unavailableError()
}

func (unavailable) Pin(_ context.Context, _ Scope, refs []Reference) []Reference { return refs }

func (unavailable) Read(context.Context, ReadRequest) (HistoryPage, error) {
	return HistoryPage{}, unavailableError()
}

func (unavailable) Describe(context.Context, DisplayRequest) Display { return Display{} }

func unavailableError() error {
	return apperr.New(http.StatusBadRequest, apperr.ReferenceScopeUnavailable, "reference scope unavailable", nil)
}

type Reference = conversationwire.Reference
type ReferenceKind = conversationwire.ReferenceKind
type SearchResult = conversationwire.SearchResult
type HistoryPage = conversationwire.ConversationHistoryPage

const (
	ConversationReference = conversationwire.ConversationReference
	IssueReference        = conversationwire.IssueReference
	PullReference         = conversationwire.PullReference
	DiscussionReference   = conversationwire.DiscussionReference
	ArtifactReference     = conversationwire.ArtifactReference

	ConversationLane = conversationwire.ConversationLane
	GitHubLane       = conversationwire.GitHubLane
	DiscussionLane   = conversationwire.DiscussionLane
	ArtifactLane     = conversationwire.ArtifactLane

	ArtifactDeleted = conversationwire.ReferenceErrorDeleted
)

func UnsupportedLane(q SearchQuery) error {
	return apperr.New(http.StatusBadRequest, apperr.ReferenceLaneInvalid,
		fmt.Sprintf("unsupported reference search lane %q", q.Lane), map[string]any{"lane": string(q.Lane)})
}

func UnsupportedKind(kind ReferenceKind) error {
	return apperr.New(http.StatusBadRequest, apperr.ReferenceKindInvalid,
		fmt.Sprintf("unsupported reference kind %q", kind), map[string]any{"kind": kind})
}

func TooManyReferences(limit int) error {
	return apperr.New(http.StatusBadRequest, apperr.ReferenceLimit,
		fmt.Sprintf("a message can include at most %d references", limit), map[string]any{"limit": limit})
}

// These formatters use the reader's language and the existing prompt catalog.
func (req DisplayRequest) ArtifactDeletedText(data map[string]any) string {
	return prompts.Text(req.Language, prompts.ReferenceArtifactDeleted, prompts.Args(data))
}

func (req DisplayRequest) ArtifactEntryText(data map[string]any) string {
	return prompts.Text(req.Language, prompts.ReferenceArtifactEntry, prompts.Args(data))
}

func (req DisplayRequest) ArtifactUnavailableText(data map[string]any) string {
	return prompts.Text(req.Language, prompts.ReferenceArtifactUnavailable, prompts.Args(data))
}

func (req DisplayRequest) SessionIndexText(data map[string]any) string {
	return prompts.Text(req.Language, prompts.ReferenceIndexSession, prompts.Args(data))
}
