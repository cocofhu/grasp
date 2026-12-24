package gateway

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"
)

func TestSSHForwardChecksDeadlineBeforeWrite(t *testing.T) {
	client, peer := net.Pipe()
	defer func() { _ = client.Close(); _ = peer.Close() }()
	conn := &forwardSocket{Conn: client}
	// Mimic a process resuming before its network timer gets scheduled.
	past := time.Now().Add(-time.Second)
	conn.until.Store(&past)
	if err := client.SetWriteDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if n, err := conn.Write([]byte("stale")); n != 0 || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("stale write: %d, %v", n, err)
	}
}
