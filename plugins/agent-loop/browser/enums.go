package browser

// MouseEventType identifies a pointer event from the preview client.
//
//grasp:enum
type MouseEventType string

const (
	mouseMove  MouseEventType = "move"
	mouseDown  MouseEventType = "down"
	mouseUp    MouseEventType = "up"
	mouseWheel MouseEventType = "wheel"
)

// MouseButton identifies the pointer button reported by the preview client.
//
//grasp:enum
type MouseButton string

const (
	MouseButtonLeft   MouseButton = "left"
	MouseButtonMiddle MouseButton = "middle"
	MouseButtonRight  MouseButton = "right"
	MouseButtonNone   MouseButton = "none"
)

// KeyEventType identifies a keyboard event from the preview client.
//
//grasp:enum
type KeyEventType string

const (
	keyEventDown KeyEventType = "down"
	keyEventUp   KeyEventType = "up"
	keyEventChar KeyEventType = "char"
)

// navigationAction identifies the history navigation actions exposed to the preview client.
//
//grasp:enum
type navigationAction string

const (
	navigateReload  navigationAction = "reload"
	navigateBack    navigationAction = "back"
	navigateForward navigationAction = "forward"
)
