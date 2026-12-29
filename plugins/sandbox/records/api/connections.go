package api

// ConnectionRecord carries persisted data used by the desktop and proxy
// entry points. The display view is assembled separately with live status.
type ConnectionRecord struct {
	ProjectID    string `json:"-"`
	ProjectOwner string `json:"-"`
	ID           uint
	Name         string

	Status      string
	Running     bool
	SupportsIDE bool
	SupportsACP bool
	Token       string
}

// DoctorSandboxCreated identifies the guest created by the local diagnostic.
type DoctorSandboxCreated struct {
	ID string `json:"id"`
}
