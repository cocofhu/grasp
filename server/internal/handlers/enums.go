package handlers

// previewClientMessage identifies a browser message accepted by the preview socket.
//
//grasp:enum
type previewClientMessage string

const (
	previewClientMessageClipboard      previewClientMessage = "clipboard"
	previewClientMessageClipboardWatch previewClientMessage = "clipboard-watch"
	previewClientMessageClipboardReset previewClientMessage = "clipboard-reset"
	previewClientMessageClipboardCheck previewClientMessage = "clipboard-check"
	previewClientMessageNavigate       previewClientMessage = "navigate"
	previewClientMessageInspect        previewClientMessage = "inspect"
)

// previewNavigateAction identifies the browser navigation operation.
//
//grasp:enum
type previewNavigateAction string

const (
	previewNavigateActionGoto previewNavigateAction = "goto"
	previewNavigateActionOpen previewNavigateAction = "open"
)

// terminalClientMessage identifies terminal input or a window resize from the browser.
//
//grasp:enum
type terminalClientMessage string

const (
	terminalClientMessageUnset  terminalClientMessage = ""
	terminalClientMessageInput  terminalClientMessage = "input"
	terminalClientMessageResize terminalClientMessage = "resize"
)

// desktopHolder identifies who currently controls the sandbox desktop.
//
//grasp:enum
type desktopHolder string

const (
	desktopHolderUser  desktopHolder = "user"
	desktopHolderAgent desktopHolder = "agent"
)

const (
	// deletionResult is the acknowledgment returned by a resource deletion endpoint.
	deletionResultDeleted = "deleted"
)
