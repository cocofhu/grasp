// Package sshaccess describes one authorized connection to a sandbox.
package sshaccess

import (
	"context"

	"golang.org/x/crypto/ssh"
)

// Sessions grants and revalidates access to one sandbox at a time.
type Sessions interface {
	// AuthorizeSSH reports whether username may enter sandbox id. The error
	// text is shown to the client, so it must not reveal whether id exists.
	AuthorizeSSH(username string, id uint) error
	// AcquireSSH wakes the authorized target and returns a renewable lease.
	// The context bounds acquisition only. Loss of the lease ends the forward.
	AcquireSSH(ctx context.Context, username string, id uint) (Lease, error)
	// TouchActivity records access for display.
	TouchActivity(id uint)
}

// Forward opens channels on the leased connection and reports remote closure.
// Only the lease owner controls the transport and its deadlines.
type Forward interface {
	OpenChannel(name string, data []byte) (ssh.Channel, <-chan *ssh.Request, error)
	Wait() error
}

// Lease holds the sandbox against idle reclaim while Forward is in use.
// Release closes the forward, stops renewal and drops the hold, in that order.
// It is safe to call again, including after Wait reports lease loss.
type Lease struct {
	Forward
	Release func()
}
