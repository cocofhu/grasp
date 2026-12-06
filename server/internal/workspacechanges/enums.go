package workspacechanges

// ViewStatus reports the availability of workspace changes.
//
//grasp:enum
type ViewStatus string

const (
	ViewNoRepositories ViewStatus = "no_repositories"
	ViewUnavailable    ViewStatus = "unavailable"
	ViewReady          ViewStatus = "ready"
	ViewPending        ViewStatus = "pending"
)
