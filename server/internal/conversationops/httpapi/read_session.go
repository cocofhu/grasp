package httpapi

import (
	"context"
	"net/http"
	"strings"

	"github.com/cocofhu/grasp/internal/apperr"
	conversationapi "github.com/cocofhu/grasp/internal/conversation/api"
	sessionapp "github.com/cocofhu/grasp/internal/conversationops/session"
)

// SessionReader scopes both reads to the same authenticated session.
type SessionReader interface {
	Get(context.Context, string, string) (*sessionapp.ConversationView, error)
	TurnStates(context.Context, string, string, []string) (map[string]conversationapi.TurnState, error)
}

// ReadSession optionally reconciles acknowledged turns without fetching
// transcript bodies. Older clients omit the query and keep the original view.
func ReadSession(ctx context.Context, reader SessionReader, id, user string, ids []string) (*conversationapi.SessionView, error) {
	if len(ids) > 32 {
		return nil, apperr.New(http.StatusBadRequest, apperr.RequestInvalid, "too many turn IDs", nil)
	}
	for _, key := range ids {
		if strings.TrimSpace(key) == "" || len(key) > 191 {
			return nil, apperr.New(http.StatusBadRequest, apperr.RequestInvalid, "invalid turn ID", nil)
		}
	}
	v, err := reader.Get(ctx, id, user)
	if err != nil {
		return nil, err
	}
	view := Session(v)
	if len(ids) > 0 && view != nil {
		view.TurnStates, err = reader.TurnStates(ctx, id, user, ids)
	}
	return view, err
}
