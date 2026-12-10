package api

import previewtypes "github.com/cocofhu/grasp/internal/preview/types"

// Session carries Live state between persistence, orchestration, and transports.
type Session = previewtypes.LiveSession

// Sessions is the state store used by the Live orchestration.
type Sessions interface {
	List(runID, nodeID string, openOnly bool) []Session
	Lookup(runID, nodeID, sid string) (*Session, error)
	Exists(sid string) bool
	Save(session *Session) error
	Delete(sid string) error
	Count(runID, nodeID string) (int64, error)
}
