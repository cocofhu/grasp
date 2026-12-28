package handlers

// terminalClientMessage identifies terminal input or a window resize from the browser.
//
//grasp:enum
type terminalClientMessage string

const (
	terminalClientMessageUnset  terminalClientMessage = ""
	terminalClientMessageInput  terminalClientMessage = "input"
	terminalClientMessageResize terminalClientMessage = "resize"
)
