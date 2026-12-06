package handlers

// previewClientMessage identifies a browser message accepted by the preview socket.
//
//grasp:enum
type previewClientMessage string

const (
	previewClientMessageClipboard previewClientMessage = "clipboard"
	previewClientMessageNavigate  previewClientMessage = "navigate"
	previewClientMessageInspect   previewClientMessage = "inspect"
)

// previewNavigateAction identifies the browser navigation operation.
//
//grasp:enum
type previewNavigateAction string

const (
	previewNavigateActionGoto previewNavigateAction = "goto"
	previewNavigateActionOpen previewNavigateAction = "open"
)

// pageBridgeMessage identifies the page bridge message being acknowledged.
//
//grasp:enum
type pageBridgeMessage string

const (
	pageBridgeMessagePageControl pageBridgeMessage = "page_control"
	pageBridgeMessagePageResult  pageBridgeMessage = "page_result"
)

// soloClientMessage identifies messages handled on a Solo chat socket.
//
//grasp:enum
type soloClientMessage string

const (
	soloClientMessageCancel soloClientMessage = "cancel"
)

// runChatClientMessage identifies review and chat requests sent over a run socket.
//
//grasp:enum
type runChatClientMessage string

const (
	runChatClientMessageReviewCancel runChatClientMessage = "review_cancel"
	runChatClientMessageReviewChat   runChatClientMessage = "review_chat"
	runChatClientMessageChat         runChatClientMessage = "chat"
)

// terminalClientMessage identifies terminal input or a window resize from the browser.
//
//grasp:enum
type terminalClientMessage string

const (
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

// auditExportFormat selects the output representation for an audit export.
//
//grasp:enum
type auditExportFormat string

const (
	auditExportFormatJSON auditExportFormat = "json"
	auditExportFormatText auditExportFormat = "text"
	auditExportFormatTxt  auditExportFormat = "txt"
)

// artifactGrouping selects grouped artifact results from the list endpoint.
//
//grasp:enum
type artifactGrouping string

const (
	artifactGroupingRun artifactGrouping = "run"
)

// workspaceChangeQueryScope limits a workspace changes request to a single turn.
//
//grasp:enum
type workspaceChangeQueryScope string

const (
	workspaceChangeQueryScopeTurn workspaceChangeQueryScope = "turn"
)

// auditTimeWindow selects a preset for the audit list time filter.
//
//grasp:enum
type auditTimeWindow string

const (
	auditTimeWindow24h auditTimeWindow = "24h"
	auditTimeWindow7d  auditTimeWindow = "7d"
	auditTimeWindow30d auditTimeWindow = "30d"
	auditTimeWindowAll auditTimeWindow = "all"
)

// artifactDirectoryFallback identifies an empty artifact directory name after sanitization.
//
//grasp:enum
type artifactDirectoryFallback string

const (
	artifactDirectoryFallbackFolder artifactDirectoryFallback = "folder"
)

// deletionResult is the acknowledgment returned by a resource deletion endpoint.
//
//grasp:enum
type deletionResult string

const deletionResultDeleted deletionResult = "deleted"
