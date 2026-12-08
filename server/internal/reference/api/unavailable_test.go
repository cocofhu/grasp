package api

import (
	"errors"
	"net/http"
	"testing"

	"github.com/cocofhu/grasp/internal/apperr"
)

func TestUnselectedModuleKeepsPlainConversationAvailable(t *testing.T) {
	module := NewModule(Bindings{})
	if refs, err := module.Prepare(t.Context(), Scope{}, nil); refs != nil || err != nil {
		t.Fatalf("plain turn returned references %v and error %v", refs, err)
	}
	_, err := module.Prepare(t.Context(), Scope{}, []ReferenceInput{{Kind: string(SoloReference), Target: "sample"}})
	var coded *apperr.Error
	if !errors.As(err, &coded) || coded.Code != apperr.ReferenceScopeUnavailable || coded.Status != http.StatusBadRequest {
		t.Fatalf("unavailable feature returned %v", err)
	}
}
