package gateway

import (
	"context"
	"net"
	"sync/atomic"
	"time"

	"golang.org/x/crypto/ssh"
)

// SSHForward keeps a gateway client's transport tied to its workspace lease.
type SSHForward struct {
	*ssh.Client
	socket *forwardSocket
}

type forwardSocket struct {
	net.Conn
	until atomic.Pointer[time.Time]
}

// Limit enforces the local safety margin even if renewal blocks. The sole
// heartbeat may extend a live connection but must never revive a stale one.
func (f *SSHForward) Limit(until time.Time) error {
	now := time.Now()
	if old := f.socket.until.Load(); !now.Before(until) || old != nil && !now.Before(*old) {
		_ = f.Close()
		return context.DeadlineExceeded
	}
	if err := f.socket.SetDeadline(until); err != nil {
		_ = f.Close()
		return err
	}
	f.socket.until.Store(&until)
	return nil
}

// Check the monotonic deadline on the write path as well. After a process
// pause the SSH writer can run before the timer or the heartbeat goroutine.
func (c *forwardSocket) Write(p []byte) (int, error) {
	if until := c.until.Load(); until != nil && !time.Now().Before(*until) {
		_ = c.Close()
		return 0, context.DeadlineExceeded
	}
	return c.Conn.Write(p)
}
