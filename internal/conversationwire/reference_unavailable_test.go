package conversationwire

import (
	"errors"
	"net/http"
	"testing"

	"github.com/cocofhu/grasp/internal/apperr"
)

func TestUnselectedModuleKeepsPlainConversationAvailable(t *testing.T) {
	module := BindReferences(nil)
	if refs, err := module.Prepare(t.Context(), ReferenceScope{}, nil); refs != nil || err != nil {
		t.Fatalf("plain turn returned references %v and error %v", refs, err)
	}
	_, err := module.Prepare(t.Context(), ReferenceScope{}, []ReferenceInput{{Kind: string(ConversationReference), Target: "sample"}})
	var coded *apperr.Error
	if !errors.As(err, &coded) || coded.Code != apperr.ReferenceScopeUnavailable || coded.Status != http.StatusBadRequest {
		t.Fatalf("unavailable feature returned %v", err)
	}
}
