package api

import "errors"

// ErrConversationSandboxGone identifies a missing workload with no saved file recovery.
var ErrConversationSandboxGone = errors.New("conversation sandbox no longer exists")

// ResidentServices describes the services advertised by the latest allocation.
// Its local adapter addresses are meaningful only to the current controller.
type ResidentServices struct {
	ACP bool
	IDE bool
}

// ErrWorkspaceBusy reports an incompatible project use or release on any controller.
var ErrWorkspaceBusy = errors.New("sandbox workspace is in use")
