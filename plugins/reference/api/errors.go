package api

import (
	"fmt"
	"net/http"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	referencecodes "github.com/cocofhu/grasp/plugins/reference/api/errcodes"
)

func UnsupportedLane(q chatref.ReferenceSearchQuery) error {
	return apperr.New(http.StatusBadRequest, referencecodes.ReferenceLaneInvalid,
		fmt.Sprintf("unsupported reference search lane %q", q.Lane), map[string]any{"lane": string(q.Lane)})
}

func UnsupportedKind(kind chatref.ReferenceKind) error {
	return apperr.New(http.StatusBadRequest, referencecodes.ReferenceKindInvalid,
		fmt.Sprintf("unsupported reference kind %q", kind), map[string]any{"kind": kind})
}

func TooManyReferences(limit int) error {
	return apperr.New(http.StatusBadRequest, referencecodes.ReferenceLimit,
		fmt.Sprintf("a message can include at most %d references", limit), map[string]any{"limit": limit})
}
