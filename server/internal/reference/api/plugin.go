package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/conversationwire"
	"github.com/cocofhu/grasp/internal/plugin"
	"github.com/cocofhu/grasp/internal/prompts"
)

// Bindings is the argument of Factory. It no longer carries operations:
// every reference source reads core capability slots.
type Bindings struct {
	// Deprecated: Solo references read soloapi.References and soloapi.ReferenceHistory.
	// The field will be removed in a later minor version.
	Solo Actions
	// Deprecated: GitHub references read hostingapi.GitHubReferenceCapability.
	// The field will be removed in a later minor version.
	Issue Actions
	// Deprecated: see Issue.
	Pull Actions
	// Deprecated: see Issue.
	Discussion Actions
}

// Module is the reference service used by core conversation endpoints.
type Module interface {
	Search(context.Context, Scope, SearchQuery) (SearchResult, error)
	Prepare(context.Context, Scope, []ReferenceInput) ([]Reference, error)
	Pin(context.Context, Scope, []Reference) []Reference
	Read(context.Context, ReadRequest) (HistoryPage, error)
	Describe(context.Context, DisplayRequest) Display
}

// Factory binds the compiled implementation to the data owners.
type Factory func(Bindings) Module

// Implementation is the slot a feature plugin fills with its Factory.
var Implementation = plugin.NewSlot[Factory]("reference")

// Bind builds the reference service selected in host. Without a plugin,
// plain conversations keep working and reference requests report that the
// feature is unavailable. Sources no longer read bindings; pass an empty value.
func Bind(host *plugin.Host, bindings Bindings) Module {
	build, ok := Implementation.Get(host)
	if !ok || build == nil {
		return unavailable{}
	}
	return build(bindings)
}

// MergeBindings combines the operations that different data owners supply
// for each reference kind. Two owners supplying the same operation is an error.
//
// Deprecated: Bindings are no longer read. MergeBindings will be removed with Bindings.
func MergeBindings(parts ...Bindings) (Bindings, error) {
	var merged Bindings
	var errs []error
	for _, part := range parts {
		var err error
		merged.Solo, err = mergeActions(merged.Solo, part.Solo, SoloReference)
		errs = append(errs, err)
		merged.Issue, err = mergeActions(merged.Issue, part.Issue, IssueReference)
		errs = append(errs, err)
		merged.Pull, err = mergeActions(merged.Pull, part.Pull, PullReference)
		errs = append(errs, err)
		merged.Discussion, err = mergeActions(merged.Discussion, part.Discussion, DiscussionReference)
		errs = append(errs, err)
	}
	return merged, errors.Join(errs...)
}

func mergeActions(into, from Actions, kind ReferenceKind) (Actions, error) {
	var errs []error
	pick := func(name string, have, add bool) bool {
		if have && add {
			errs = append(errs, fmt.Errorf("reference %s: %s is supplied twice", kind, name))
		}
		return add && !have
	}
	if pick("search", into.SearchPage != nil, from.SearchPage != nil) {
		into.SearchPage = from.SearchPage
	}
	if pick("prepare", into.PrepareReference != nil, from.PrepareReference != nil) {
		into.PrepareReference = from.PrepareReference
	}
	if pick("read", into.ReadPage != nil, from.ReadPage != nil) {
		into.ReadPage = from.ReadPage
	}
	if pick("display", into.DisplayReference != nil, from.DisplayReference != nil) {
		into.DisplayReference = from.DisplayReference
	}
	if pick("pin", into.PinReference != nil, from.PinReference != nil) {
		into.PinReference = from.PinReference
	}
	return into, errors.Join(errs...)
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
	SoloReference       = conversationwire.SoloReference
	IssueReference      = conversationwire.IssueReference
	PullReference       = conversationwire.PullReference
	DiscussionReference = conversationwire.DiscussionReference
	ArtifactReference   = conversationwire.ArtifactReference

	SoloLane       = conversationwire.SoloLane
	GitHubLane     = conversationwire.GitHubLane
	DiscussionLane = conversationwire.DiscussionLane
	ArtifactLane   = conversationwire.ArtifactLane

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
