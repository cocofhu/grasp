package chatref

import (
	"context"
	"net/http"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/kernel/i18n"
	"github.com/cocofhu/grasp/plugins/code-hosting/api/gitref"
	conversationcodes "github.com/cocofhu/grasp/plugins/conversation/api/errcodes"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
)

// ReferenceScope carries the sender and repository snapshot of the calling surface.
type ReferenceScope struct {
	SharedProjectID string
	SessionID       string
	UserID          string
	AgentName       string
	Repos           []gitref.SessionRepo
}

type projectScopeKey struct{}

// WithinProject binds the project resolved by the server for a shared chat
// or an authorized launch. Each source applies its own visibility rules.
func (s ReferenceScope) WithinProject(ctx context.Context) context.Context {
	if s.SharedProjectID == "" {
		return ctx
	}
	return context.WithValue(ctx, projectScopeKey{}, s.SharedProjectID)
}

func SharedProject(ctx context.Context) string {
	id, _ := ctx.Value(projectScopeKey{}).(string)
	return id
}

type ReferenceSearchQuery struct {
	ProjectID string   // Launch only. Saved sessions resolve their own project.
	Targets   []string // Optional exact conversation IDs from a launch draft.
	Lane      SearchLane
	Query     string
	Kinds     []string
	State     string
	Page      int
}

type ReferenceReadRequest struct {
	SessionID string
	Reference Reference
	Page      message.ConversationHistoryRequest
}

type ReferenceDisplayRequest struct {
	Language  i18n.Tag
	Reference Reference
	Index     bool
}

type ReferenceDisplay struct {
	Text        string
	GitHubGuide bool
}

// ReferenceScopes resolves the caller's saved session or launch project.
type ReferenceScopes interface {
	LaunchConversationScope(ctx context.Context, user, projectID string) (ReferenceScope, error)
	SessionReferenceScope(id, user string) (ReferenceScope, error)
}

// ReferenceSearcher scopes every picker request to the authenticated user.
type ReferenceSearcher interface {
	SearchReferences(context.Context, string, string, ReferenceSearchQuery) (SearchResult, error)
	SearchLaunchReferences(context.Context, string, string, []string, ReferenceSearchQuery) (SearchResult, error)
}

// AttachmentLookup resolves an exact user-message handle in the live destination context.
type AttachmentLookup func(ctx context.Context, language i18n.Tag, sessionID, refID string) (Reference, error)

// AttachedReader accepts only a destination and a saved handle. The selected
// source authorizes the target and interprets the stored anchor on every call.
type AttachedReader interface {
	ReadAttached(ctx context.Context, sessionID, refID string, page message.ConversationHistoryRequest) (message.ConversationHistoryPage, error)
	AttachedFile(ctx context.Context, sessionID, refID string) (attachments.FileRef, error)
}

// ReferenceService is the part of the reference plugin needed by the turn loop.
type ReferenceService interface {
	Prepare(context.Context, ReferenceScope, []ReferenceInput) ([]Reference, error)
	Pin(context.Context, ReferenceScope, []Reference) []Reference
	Describe(context.Context, ReferenceDisplayRequest) ReferenceDisplay
}

// Unavailable returns the default service for builds without reference sources.
// Plain conversations continue to work, while reference requests fail explicitly.
func Unavailable() ReferenceService { return unavailableReferences{} }

type unavailableReferences struct{}

func (unavailableReferences) Prepare(_ context.Context, _ ReferenceScope, inputs []ReferenceInput) ([]Reference, error) {
	if len(inputs) == 0 {
		return nil, nil
	}
	return nil, unavailableError()
}

func (unavailableReferences) Pin(_ context.Context, _ ReferenceScope, refs []Reference) []Reference {
	return refs
}

func (unavailableReferences) Describe(context.Context, ReferenceDisplayRequest) ReferenceDisplay {
	return ReferenceDisplay{}
}

func unavailableError() error {
	return apperr.New(http.StatusBadRequest, conversationcodes.ReferenceScopeUnavailable, "reference scope unavailable", nil)
}
