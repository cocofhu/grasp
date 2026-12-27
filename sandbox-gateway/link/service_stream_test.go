package link

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net"
	"testing"
	"time"

	"github.com/libp2p/go-yamux/v5"
)

// All targets use the same in-memory service. Session carries HTTP/1.1.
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

func exerciseService(t *testing.T, target Target, run func(*testing.T, net.Conn, halfPipe, Service, int)) {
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
	run(t, c, app, target.Service, window-len(req.packet()))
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

func readAndDrain(t *testing.T, c net.Conn, app halfPipe, service Service, _ int) {
	t.Helper()
	w, ok := c.(halfWriter)
	if !ok {
		t.Fatal("service stream does not support CloseWrite")
	}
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
	request := []byte("request\x00")
	response := bytes.Repeat([]byte("response\x00"), 8192)
	if service == Session {
		request = []byte("GET /fixture HTTP/1.1\r\nHost: fixture.test\r\n\r\n")
		header := fmt.Sprintf("HTTP/1.1 200 OK\r\nContent-Length: %d\r\n\r\n", len(response))
		response = append([]byte(header), response...)
	}
	sendThroughEOF(t, w, app, request)
	sendThroughEOF(t, app, c, response)
}

func windowPayload(t *testing.T, service Service, size int) []byte {
	t.Helper()
	if service != Session {
		return make([]byte, size)
	}
	const post = "POST /fixture HTTP/1.1\r\nHost: fixture.test\r\nContent-Length: %d\r\n\r\n"
	bodySize := size - len(fmt.Sprintf(post, size))
	header := fmt.Sprintf(post, bodySize)
	if bodySize < 1 || len(header)+bodySize != size {
		t.Fatalf("cannot fit a POST with a body into %d bytes", size)
	}
	payload := bytes.Repeat([]byte("x"), size)
	copy(payload, header)
	return payload
}

func abortBlockedWrite(t *testing.T, c net.Conn, app halfPipe, service Service, credit int) {
	t.Helper()
	// The handshake consumed part of the fixed send window. The app
	// doesn't read, so the first relay buffer cannot return enough credit.
	payload := windowPayload(t, service, credit+1)
	if n, err := c.Write(payload[:credit]); err != nil || n != credit {
		t.Fatalf("fill window: n=%d err=%v", n, err)
	}
	if err := c.SetWriteDeadline(time.Now()); err != nil {
		t.Fatal(err)
	}
	var timeout net.Error
	// For Session the probe is the final body byte of the same request.
	if n, err := c.Write(payload[credit:]); n != 0 || !errors.As(err, &timeout) || !timeout.Timeout() {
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
