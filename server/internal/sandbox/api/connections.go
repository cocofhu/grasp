package api

// ConnectionRecord carries persisted data used by the desktop and proxy
// entry points. The display view is assembled separately with live status.
type ConnectionRecord struct {
	ProjectOwner   string `json:"-"`
	ID             uint
	Name           string
	ThreadID       string
	Status         string
	Solo           bool
	Running        bool
	CodeServerPort int
	ACPPort        int
	Token          string
}

// DoctorSandboxCreated identifies the guest created by the local diagnostic.
type DoctorSandboxCreated struct {
	ID string `json:"id"`
}
