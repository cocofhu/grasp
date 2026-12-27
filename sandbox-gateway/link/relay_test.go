package link

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"sync/atomic"
	"testing"
	"time"
)

// A pair of pipes gives each direction its own EOF without a TCP listener.
type halfPipe struct {
	net.Conn
	out net.Conn
}

func (c halfPipe) Write(p []byte) (int, error) { return c.out.Write(p) }
func (c halfPipe) CloseWrite() error           { return c.out.Close() }
func (c halfPipe) Close() error                { return errors.Join(c.Conn.Close(), c.out.Close()) }

func halfPipes(t *testing.T) (halfPipe, halfPipe) {
	t.Helper()
	ar, bw := net.Pipe()
	br, aw := net.Pipe()
	for _, c := range []net.Conn{ar, bw, br, aw} {
		t.Cleanup(func() { _ = c.Close() })
		if err := c.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	return halfPipe{ar, aw}, halfPipe{br, bw}
}

func startRelay(ctx context.Context, a, b net.Conn) <-chan struct{} {
	done := make(chan struct{})
	go func() {
		Relay(ctx, a, b)
		close(done)
	}()
	return done
}

func waitRelay(t *testing.T, name string, done <-chan struct{}) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatalf("%s still blocked", name)
	}
}

type halfWriter interface {
	io.Writer
	CloseWrite() error
}

func sendThroughEOF(t *testing.T, from halfWriter, to io.Reader, payload []byte) {
	t.Helper()
	sent := make(chan error, 1)
	go func() {
		_, err := from.Write(payload)
		sent <- errors.Join(err, from.CloseWrite())
	}()
	got, err := io.ReadAll(to)
	if err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("drain got %d of %d bytes, err=%v", len(got), len(payload), err)
	}
	if err := <-sent; err != nil {
		t.Fatal(err)
	}
}

func TestRelayDrainsAfterEOF(t *testing.T) {
	client, a := halfPipes(t)
	b, service := halfPipes(t)
	done := startRelay(t.Context(), a, b)
	sendThroughEOF(t, client, service, []byte("request"))
	sendThroughEOF(t, service, client, bytes.Repeat([]byte("last response\x00"), 16384))
	waitRelay(t, "both clean copies", done)
}

// A full close can retire the stream before a reset reaches its peer.
type observedStream struct {
	halfPipe
	resets atomic.Int32
	closed atomic.Bool
}

func (c *observedStream) Reset() error {
	if !c.closed.Load() {
		c.resets.Add(1)
	}
	return nil
}

func (c *observedStream) Close() error {
	c.closed.Store(true)
	return c.halfPipe.Close()
}

type failedHalfClose struct{ *observedStream }

func (c failedHalfClose) CloseWrite() error { return io.ErrClosedPipe }

func TestRelayInterrupt(t *testing.T) {
	for _, cause := range []string{"read", "closeWrite", "cancelBeforeStart", "cancel", "cancelAfterEOF"} {
		t.Run(cause, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			client, a := halfPipes(t)
			b, service := halfPipes(t)
			stream := &observedStream{halfPipe: b}
			var dst net.Conn = stream
			if cause == "closeWrite" {
				dst = failedHalfClose{stream}
			}
			if cause == "cancelBeforeStart" {
				cancel()
			}
			done := startRelay(ctx, a, dst)
			switch cause {
			case "read":
				// Closing the local read end produces a non-EOF error.
				_ = a.Conn.Close()
			case "closeWrite":
				_ = client.CloseWrite()
			case "cancel":
				cancel()
			case "cancelAfterEOF":
				sendThroughEOF(t, client, service, []byte("request"))
				cancel()
			}
			waitRelay(t, cause, done)
			if !stream.closed.Load() || stream.resets.Load() != 1 {
				t.Fatalf("closed=%v resets before close=%d", stream.closed.Load(), stream.resets.Load())
			}
			if _, err := client.Read(make([]byte, 1)); !errors.Is(err, io.EOF) {
				t.Fatalf("other endpoint left open: %v", err)
			}
		})
	}
}

func TestRelayWithoutHalfClose(t *testing.T) {
	x, a := net.Pipe()
	b, y := net.Pipe()
	for _, c := range []net.Conn{x, a, b, y} {
		t.Cleanup(func() { _ = c.Close() })
	}
	if err := y.SetReadDeadline(time.Now().Add(3 * time.Second)); err != nil {
		t.Fatal(err)
	}
	done := startRelay(t.Context(), a, b)
	_ = x.Close()
	waitRelay(t, "full-close only", done)
	if _, err := y.Read(make([]byte, 1)); !errors.Is(err, io.EOF) {
		t.Fatalf("peer still open: %v", err)
	}
}
