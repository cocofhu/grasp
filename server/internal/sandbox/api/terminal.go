package api

import "context"

// TerminalTarget describes the resident whose accessible workspace will be opened.
type TerminalTarget struct {
	Name, Token string
	Resume      func(context.Context) error
	NotRunning  func(string) error
}
