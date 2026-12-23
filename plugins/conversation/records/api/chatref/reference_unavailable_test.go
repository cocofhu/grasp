package chatref

import (
	"errors"
	"net/http"
	"testing"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	conversationcodes "github.com/cocofhu/grasp/plugins/conversation/api/errcodes"
)

func TestUnselectedModuleKeepsPlainConversationAvailable(t *testing.T) {
	module := BindReferences(nil)
	if refs, err := module.Prepare(t.Context(), ReferenceScope{}, nil); refs != nil || err != nil {
		t.Fatalf("plain turn returned references %v and error %v", refs, err)
	}
	scope := ReferenceScope{SessionID: "chat"}
	saved := Reference{ID: "pin", Kind: ReferenceKindArtifact, Target: "report", Anchor: "3"}
	_, prepareErr := module.Prepare(t.Context(), scope, []ReferenceInput{{Kind: string(ReferenceKindConversation), Target: "sample"}})
	_, searchErr := module.Search(t.Context(), scope, ReferenceSearchQuery{Query: "report"})
	_, readErr := module.Read(t.Context(), ReferenceReadRequest{SessionID: scope.SessionID, Reference: saved})
	for op, err := range map[string]error{"prepare": prepareErr, "search": searchErr, "read": readErr} {
		var coded *apperr.Error
		if !errors.As(err, &coded) || coded.Code != conversationcodes.ReferenceScopeUnavailable || coded.Status != http.StatusBadRequest {
			t.Errorf("%s returned %v", op, err)
		}
	}
	if got := module.Pin(t.Context(), scope, []Reference{saved}); len(got) != 1 || got[0] != saved {
		t.Fatalf("existing pin changed: %+v", got)
	}
	if got := module.Describe(t.Context(), ReferenceDisplayRequest{Reference: saved}); got != (ReferenceDisplay{}) {
		t.Fatalf("unavailable provider emitted instructions: %+v", got)
	}
}
