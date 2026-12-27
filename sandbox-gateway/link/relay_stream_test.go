package link

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"testing"
	"time"

	"github.com/libp2p/go-yamux/v5"
)

// A stream releases its window reservation when yamux retires it.
type windowLease struct {
	released chan struct{}
}

func (*windowLease) ReserveMemory(int, uint8) error { return nil }
func (*windowLease) ReleaseMemory(int)              {}
func (w *windowLease) Done()                        { w.released <- struct{}{} }

func memorySessions(t *testing.T) (*yamux.Session, *yamux.Session, int, <-chan struct{}) {
	t.Helper()
	x, y := net.Pipe()
	t.Cleanup(func() { _ = x.Close(); _ = y.Close() })
	cfg := config()
	// Keep the window fixed so the producer can hit its limit without a timer.
	cfg.MaxStreamWindowSize = cfg.InitialStreamWindowSize
	released := make(chan struct{}, 4)
	track := func() (yamux.MemoryManager, error) {
		return &windowLease{released: released}, nil
	}
	a, err := yamux.Client(x, cfg, track)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close() })
	b, err := yamux.Server(y, cfg, track)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = b.Close() })
	return a, b, int(cfg.InitialStreamWindowSize), released
}

func memoryStream(t *testing.T, a, b *yamux.Session) (*yamux.Stream, *yamux.Stream) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	left, err := a.OpenStream(ctx)
	if err != nil {
		t.Fatal(err)
	}
	right, err := b.AcceptStream()
	if err != nil {
		t.Fatal(err)
	}
	return left, right
}

func checkNeighbor(t *testing.T, c net.Conn, tag byte) {
	t.Helper()
	data := bytes.Repeat([]byte{tag, 0, 0xff, tag}, 2048)
	got := make([]byte, len(data))
	if err := c.SetDeadline(time.Now().Add(3 * time.Second)); err != nil {
		t.Fatal(err)
	}
	for i := range 32 {
		data[0] = byte(i)
		if _, err := c.Write(data); err != nil {
			t.Fatal(err)
		}
		if _, err := io.ReadFull(c, got); err != nil || !bytes.Equal(got, data) {
			t.Fatalf("neighbor block %d: %v", i, err)
		}
	}
}

func TestRelaySlowStream(t *testing.T) {
	for _, cause := range []string{"closeAfterEOF", "writeFailure", "cancel", "resume"} {
		t.Run(cause, func(t *testing.T) { checkBlockedRelay(t, cause) })
	}
}

func checkBlockedRelay(t *testing.T, cause string) {
	t.Helper()
	a, b, window, released := memorySessions(t)
	left, right := memoryStream(t, a, b)
	neighbor, echoSide := memoryStream(t, a, b)
	echoDone := make(chan error, 1)
	go func() {
		_, err := io.Copy(echoSide, echoSide)
		echoDone <- errors.Join(err, echoSide.Close())
	}()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	client, sink := halfPipes(t)
	src, producer := halfPipes(t)
	local := startRelay(ctx, sink, left)
	remote := startRelay(t.Context(), right, src)
	if cause == "closeAfterEOF" || cause == "resume" {
		// Force the first copy in both relays to finish cleanly.
		sendThroughEOF(t, client, producer, []byte("request"))
	}
	// The client initially reads nothing. Hand off a full window and the
	// next byte to the remote copy, which must wait for window credit.
	payload := bytes.Repeat([]byte{0x5a}, window+1)
	if _, err := producer.Write(payload); err != nil {
		t.Fatal(err)
	}
	checkNeighbor(t, neighbor, 1)
	select {
	case <-remote:
		t.Fatal("blocked producer exited before interruption")
	case <-local:
		t.Fatal("slow consumer exited before interruption")
	default:
	}
	switch cause {
	case "closeAfterEOF":
		_ = client.Close()
	case "writeFailure":
		_ = client.Conn.Close()
	case "cancel":
		cancel()
	case "resume":
		if err := producer.CloseWrite(); err != nil {
			t.Fatal(err)
		}
		if got, err := io.ReadAll(client); err != nil || !bytes.Equal(got, payload) {
			t.Fatalf("resumed response got %d of %d bytes: %v", len(got), len(payload), err)
		}
	}
	waitRelay(t, "local copy", local)
	waitRelay(t, "remote copy", remote)
	if cause != "resume" {
		if _, err := producer.Write([]byte{1}); !errors.Is(err, io.ErrClosedPipe) {
			t.Fatalf("producer not released: %v", err)
		}
	}
	checkNeighbor(t, neighbor, 2)
	checkWindows(t, a, b, released, 1)
	if err := neighbor.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-echoDone:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("neighbor did not exit")
	}
	checkWindows(t, a, b, released, 0)
}

func checkWindows(t *testing.T, a, b *yamux.Session, released <-chan struct{}, want int) {
	t.Helper()
	waitRelay(t, "first window release", released)
	waitRelay(t, "second window release", released)
	if a.IsClosed() || b.IsClosed() || a.NumStreams() != want || b.NumStreams() != want {
		t.Fatalf("expected %d streams on each open session, got %d/%d", want, a.NumStreams(), b.NumStreams())
	}
}
