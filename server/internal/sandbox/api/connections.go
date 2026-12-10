package api

import "time"

// ConnectionRecord carries persisted data used by the desktop and proxy
// entry points. The display view is assembled separately with live status.
type ConnectionRecord struct {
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

// ArchivedLog is a captured sandbox output, with its original attribution
// and capture metadata.
type ArchivedLog struct {
	ID        uint
	Name      string
	RunID     string
	NodeID    string
	Profile   string
	Content   string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// DoctorSandboxCreated identifies the guest created by the local diagnostic.
type DoctorSandboxCreated struct {
	ID string `json:"id"`
}
