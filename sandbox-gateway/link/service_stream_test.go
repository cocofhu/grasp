package link

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/libp2p/go-yamux/v5"
)

// Only the target changes. No service-specific protocol or address is used.
func TestServiceStreamsInMemory(t *testing.T) {
	for _, tc := range []struct {
		name        string
		target      Target
		invalidPort uint16
	}{
		{"session", Target{Service: Session}, 5173},
		{"ide", Target{Service: IDE}, 5173},
		{"ssh", Target{Service: SSH}, 5173},
		{"browser", Target{Service: Browser}, 5173},
		{"desktop", Target{Service: Desktop}, 5173},
		{"activity", Target{Service: Activity}, 5173},
		{"application", Target{Service: Application, Port: 5173}, 6095},
		{"belowReserved", Target{Service: Application, Port: 6089}, 6090},
		{"aboveReserved", Target{Service: Application, Port: 6100}, 6099},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rejectServicePort(t, tc.target, tc.invalidPort)
			t.Run("readAndDrain", func(t *testing.T) { exerciseService(t, tc.target, readAndDrain) })
			t.Run("blockedWrite", func(t *testing.T) { exerciseService(t, tc.target, abortBlockedWrite) })
		})
	}
}

func rejectServicePort(t *testing.T, bad Target, port uint16) {
	t.Helper()
	bad.Port = port
	// A malformed target must fail even before consulting the registry.
	req := OpenRequest{Target: bad, Operation: rand.Text(), Connection: rand.Text()}
	var reg Registry
	if c, err := reg.Request(t.Context(), "fixture", req); c != nil || !errors.Is(err, ErrService) {
		t.Fatalf("invalid target %+v returned %v", bad, err)
	}
}

func exerciseService(t *testing.T, target Target, run func(*testing.T, *yamux.Stream, halfPipe, int)) {
	t.Helper()
	a, b, window, released := memorySessions(t)
	req := OpenRequest{Target: target, Operation: rand.Text(), Connection: rand.Text()}
	var reg Registry
	conn := &Connection{peer: a}
	if !reg.Install("fixture", conn, req.Connection, func(ctx context.Context) bool { return ctx.Err() == nil }) {
		t.Fatal("install in-memory session")
	}
	defer reg.Remove("fixture", conn)

	socket, app := halfPipes(t)
	cleaned := make(chan struct{})
	done := make(chan error, 1)
	ctx := t.Context()
	go func() {
		stream, err := b.AcceptStream()
		if err == nil {
			err = ServeService(stream, func(got OpenRequest) (func(net.Conn), func(), error) {
				if got != req {
					return nil, nil, ErrService
				}
				return func(c net.Conn) { Relay(ctx, c, socket) }, func() {
					_ = socket.Close()
					close(cleaned)
				}, nil
			})
			_ = stream.Close()
		}
		done <- err
	}()

	open, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	c, err := reg.Request(open, "fixture", req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	if err = c.SetDeadline(time.Now().Add(3 * time.Second)); err != nil {
		t.Fatal(err)
	}
	run(t, c.(*yamux.Stream), app, window-len(req.packet()))
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("service did not return")
	}
	waitRelay(t, "service cleanup", cleaned)
	checkWindows(t, a, b, released, 0)
}

func readAndDrain(t *testing.T, c *yamux.Stream, app halfPipe, _ int) {
	t.Helper()
	if err := c.SetReadDeadline(time.Now()); err != nil {
		t.Fatal(err)
	}
	var timeout net.Error
	if n, err := c.Read(make([]byte, 1)); n != 0 || !errors.As(err, &timeout) || !timeout.Timeout() {
		t.Fatalf("idle read: n=%d err=%v", n, err)
	}
	if err := c.SetReadDeadline(time.Now().Add(3 * time.Second)); err != nil {
		t.Fatal(err)
	}
	sendThroughEOF(t, c, app, []byte("request"))
	sendThroughEOF(t, app, c, bytes.Repeat([]byte("response\x00"), 8192))
}

func abortBlockedWrite(t *testing.T, c *yamux.Stream, app halfPipe, credit int) {
	t.Helper()
	// The handshake consumed part of the fixed send window. The app
	// doesn't read, so the first relay buffer cannot return enough credit.
	if n, err := c.Write(make([]byte, credit)); err != nil || n != credit {
		t.Fatalf("fill window: n=%d err=%v", n, err)
	}
	if err := c.SetWriteDeadline(time.Now()); err != nil {
		t.Fatal(err)
	}
	var timeout net.Error
	if n, err := c.Write([]byte{1}); n != 0 || !errors.As(err, &timeout) || !timeout.Timeout() {
		t.Fatalf("blocked write: n=%d err=%v", n, err)
	}
	if err := c.SetWriteDeadline(time.Time{}); err != nil {
		t.Fatal(err)
	}
	_ = app.Conn.Close()
	var reset *yamux.StreamError
	if n, err := c.Read(make([]byte, 1)); n != 0 || !errors.As(err, &reset) || !reset.Remote {
		t.Fatalf("missing peer reset: n=%d err=%v", n, err)
	}
}
