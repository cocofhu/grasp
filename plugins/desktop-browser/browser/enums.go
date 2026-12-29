package browser

// navigationAction identifies the history navigation actions exposed to the preview client.
//
//grasp:enum
type navigationAction string

const (
	navigateReload  navigationAction = "reload"
	navigateBack    navigationAction = "back"
	navigateForward navigationAction = "forward"
)
