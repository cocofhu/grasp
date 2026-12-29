// Package projectstate defines archive, restore and deletion receipts.
package projectstate

//grasp:enum
type LifecycleAction string

const (
	ArchiveProject LifecycleAction = "archive"
	RestoreProject LifecycleAction = "restore"
	DeleteProject  LifecycleAction = "delete"
)

type LifecycleRequest struct {
	Action       LifecycleAction `json:"action"`
	Name         string          `json:"name"`
	Confirmation string          `json:"confirmation"`
	Expires      int64           `json:"expires"`
	Resume       string          `json:"resume"`
}

type LifecycleView struct {
	ID             string          `json:"id"`
	Name           string          `json:"name"`
	Action         LifecycleAction `json:"action"`
	Operation      string          `json:"operation"`
	Confirmation   string          `json:"confirmation"`
	Expires        int64           `json:"expires"`
	OtherSessions  int             `json:"otherSessions"`
	Members        int             `json:"members"`
	Spaces         int             `json:"spaces"`
	IsolatedSpaces int             `json:"isolatedSpaces"`
	BusySpaces     int             `json:"busySpaces"`
	Repositories   int             `json:"repositories"`
	Sessions       int             `json:"sessions"`
	Services       int             `json:"services"`
	Points         int             `json:"points"`
	Running        bool            `json:"running"`
	Pending        bool            `json:"pending"`
	Failed         bool            `json:"failed"`
	Complete       bool            `json:"complete"`
	Blockers       []string        `json:"blockers"`
}

// ResourceImpact identifies the live allocation and saved material without
// returning credentials, file contents or session titles.
type ResourceImpact struct {
	Allocated        bool
	Stamp            string
	Running          bool
	Points, Services int
	Busy, Unverified bool
}
