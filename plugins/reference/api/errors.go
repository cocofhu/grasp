package api

import (
	"fmt"
	"net/http"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/conversationwire"
)

func UnsupportedLane(q conversationwire.ReferenceSearchQuery) error {
	return apperr.New(http.StatusBadRequest, apperr.ReferenceLaneInvalid,
		fmt.Sprintf("unsupported reference search lane %q", q.Lane), map[string]any{"lane": string(q.Lane)})
}

func UnsupportedKind(kind conversationwire.ReferenceKind) error {
	return apperr.New(http.StatusBadRequest, apperr.ReferenceKindInvalid,
		fmt.Sprintf("unsupported reference kind %q", kind), map[string]any{"kind": kind})
}

func TooManyReferences(limit int) error {
	return apperr.New(http.StatusBadRequest, apperr.ReferenceLimit,
		fmt.Sprintf("a message can include at most %d references", limit), map[string]any{"limit": limit})
}
