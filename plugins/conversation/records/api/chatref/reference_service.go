package chatref

import (
	"context"
	"net/http"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/kernel/i18n"
	"github.com/cocofhu/grasp/kernel/registry"
	"github.com/cocofhu/grasp/plugins/code-hosting/api/gitref"
	conversationcodes "github.com/cocofhu/grasp/plugins/conversation/api/errcodes"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
)

// ReferenceScope carries the sender and repository snapshot of the calling surface.
type ReferenceScope struct {
	SessionID string
	UserID    string
	AgentName string
	Repos     []gitref.SessionRepo
}

type ReferenceSearchQuery struct {
	Lane  SearchLane
	Query string
	Kinds []string
	State string
	Page  int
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

// ReferenceSearcher scopes every picker request to the authenticated user.
type ReferenceSearcher interface {
	SearchReferences(context.Context, string, string, ReferenceSearchQuery) (SearchResult, error)
	SearchLaunchReferences(context.Context, string, string, []string, ReferenceSearchQuery) (SearchResult, error)
}

// ReferenceService is the reference service used by core conversation endpoints.
type ReferenceService interface {
	Search(context.Context, ReferenceScope, ReferenceSearchQuery) (SearchResult, error)
	Prepare(context.Context, ReferenceScope, []ReferenceInput) ([]Reference, error)
	Pin(context.Context, ReferenceScope, []Reference) []Reference
	Read(context.Context, ReferenceReadRequest) (message.ConversationHistoryPage, error)
	Describe(context.Context, ReferenceDisplayRequest) ReferenceDisplay
}

// ReferenceProvider holds the service assembled by the reference plugin from
// the registered capabilities of its data owners.
var ReferenceProvider = registry.NewSlot[ReferenceService]("reference")

// BindReferences selects the registered service. Without the plugin, plain conversations
// keep working and reference requests report that the feature is unavailable.
func BindReferences(host *registry.Host) ReferenceService {
	service, ok := ReferenceProvider.Get(host)
	if !ok || service == nil {
		return unavailableReferences{}
	}
	return service
}

type unavailableReferences struct{}

func (unavailableReferences) Search(context.Context, ReferenceScope, ReferenceSearchQuery) (SearchResult, error) {
	return SearchResult{}, unavailableError()
}

func (unavailableReferences) Prepare(_ context.Context, _ ReferenceScope, inputs []ReferenceInput) ([]Reference, error) {
	if len(inputs) == 0 {
		return nil, nil
	}
	return nil, unavailableError()
}

func (unavailableReferences) Pin(_ context.Context, _ ReferenceScope, refs []Reference) []Reference {
	return refs
}

func (unavailableReferences) Read(context.Context, ReferenceReadRequest) (message.ConversationHistoryPage, error) {
	return message.ConversationHistoryPage{}, unavailableError()
}

func (unavailableReferences) Describe(context.Context, ReferenceDisplayRequest) ReferenceDisplay {
	return ReferenceDisplay{}
}

func unavailableError() error {
	return apperr.New(http.StatusBadRequest, conversationcodes.ReferenceScopeUnavailable, "reference scope unavailable", nil)
}
