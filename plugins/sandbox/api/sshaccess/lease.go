// Package sshaccess describes one authorized connection to a sandbox.
package sshaccess

import "golang.org/x/crypto/ssh"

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
