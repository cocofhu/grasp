package routes

// previewClientMessage identifies a browser message accepted by the preview socket.
//
//grasp:enum
type previewClientMessage string

const (
	previewClientMessageAudio          previewClientMessage = "audio"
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

// desktopHolder identifies who currently controls the sandbox desktop.
//
//grasp:enum
type desktopHolder string

const (
	desktopHolderUser  desktopHolder = "user"
	desktopHolderAgent desktopHolder = "agent"
)
