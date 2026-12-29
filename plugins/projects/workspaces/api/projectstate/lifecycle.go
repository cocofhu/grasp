// Package projectstate defines archive, restore and deletion receipts.
package projectstate

//grasp:enum
type LifecycleAction string

const (
	ArchiveProject LifecycleAction = "archive"
	RestoreProject LifecycleAction = "restore"
	DeleteProject  LifecycleAction = "delete"
	// DiscardProject is the stored and internal action for an owner-confirmed
	// deletion without a checkout. It is never accepted as a wire action.
	DiscardProject LifecycleAction = "discard"
)

func (a LifecycleAction) IsDeletion() bool {
	return a == DeleteProject || a == DiscardProject
}

type LifecycleRequest struct {
	Direct       bool            `json:"direct,omitempty"`
	Cascade      bool            `json:"cascade,omitempty"`
	Action       LifecycleAction `json:"action"`
	Name         string          `json:"name"`
	Confirmation string          `json:"confirmation"`
	Expires      int64           `json:"expires"`
	Resume       string          `json:"resume"`
}

type LifecycleView struct {
	Direct             bool            `json:"direct,omitempty"`
	DirectConfirmation string          `json:"directConfirmation,omitempty"`
	ID                 string          `json:"id"`
	Name               string          `json:"name"`
	Action             LifecycleAction `json:"action"`
	Operation          string          `json:"operation"`
	Confirmation       string          `json:"confirmation"`
	Expires            int64           `json:"expires"`
	OtherSessions      int             `json:"otherSessions"`
	Members            int             `json:"members"`
	Spaces             int             `json:"spaces"`
	IsolatedSpaces     int             `json:"isolatedSpaces"`
	BusySpaces         int             `json:"busySpaces"`
	Repositories       int             `json:"repositories"`
	Sessions           int             `json:"sessions"`
	Services           int             `json:"services"`
	Points             int             `json:"points"`
	Running            bool            `json:"running"`
	Pending            bool            `json:"pending"`
	Failed             bool            `json:"failed"`
	Complete           bool            `json:"complete"`
	Blockers           []string        `json:"blockers"`
}

// ResourceImpact identifies the live allocation and saved material without
// returning credentials, file contents or session titles.
type ResourceImpact struct {
	CanDiscard       bool // A stopped or failed resident eligible for separately confirmed removal.
	Allocated        bool
	Stamp            string
	Running          bool
	Points, Services int
	Busy, Unverified bool
	ChatsOnly        bool // Busy solely with conversation work, subject to a fresh probe after closure.
}
