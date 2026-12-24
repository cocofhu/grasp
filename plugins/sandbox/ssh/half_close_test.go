package sshgateway

import (
	"io"
	"net"
	"path/filepath"
	"testing"
	"time"
)

// A service can finish sending its response while it still expects an
// acknowledgement. Neither end should need a full channel close to see EOF.
func TestForwardPropagatesEOFBeforeClientFinishesWriting(t *testing.T) {
	for _, network := range []string{"tcp", "unix"} {
		t.Run(network, func(t *testing.T) { checkForwardHalfClose(t, network) })
	}
}
func checkForwardHalfClose(t *testing.T, network string) {
	t.Helper()
	address := "127.0.0.1:0"
	if network == "unix" {
		address = filepath.Join(t.TempDir(), "svc.sock")
	}
	l, err := net.Listen(network, address)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	h := newHarness(t, Options{})
	client := h.mustDial(t, "sbx-1")
	stream, err := client.Dial(network, l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stream.Close() }()
	svc, err := l.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = svc.Close() }()
	if err := svc.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(svc, "ready"); err != nil {
		t.Fatal(err)
	}
	if err := svc.(interface{ CloseWrite() error }).CloseWrite(); err != nil {
		t.Fatal(err)
	}
	waitForEOF(t, stream)
	if _, err := io.WriteString(stream, "ack"); err != nil {
		t.Fatal(err)
	}
	if err := stream.Close(); err != nil {
		t.Fatal(err)
	}
	ack, err := io.ReadAll(svc)
	if err != nil || string(ack) != "ack" {
		t.Fatalf("reverse direction lost after EOF: %q, %v", ack, err)
	}
}
func waitForEOF(t *testing.T, stream net.Conn) {
	t.Helper()
	result := make(chan error, 1)

	go func() {
		data, err := io.ReadAll(stream)
		if err == nil && string(data) != "ready" {
			err = io.ErrUnexpectedEOF
		}
		result <- err
	}()
	select {
	case err := <-result:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("gateway waited for client close before forwarding EOF")
	}
}
