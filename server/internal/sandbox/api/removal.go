package api

import "context"

// Removal describes the Sandbox record and its operations during one deletion.
type Removal struct {
	Name, HomeDir    string
	Solo             bool
	Busy             func() bool
	ArchiveWorkspace func(context.Context)
	BeginCleanup     func() error
	CloseAndArchive  func(context.Context)
	MarkReleased     func() error
	Prune            func(context.Context) error
	CleanupFailure   func(error, bool) error
	NotifySolo       func()
	Delete           func() error
	Complete         func()
}
