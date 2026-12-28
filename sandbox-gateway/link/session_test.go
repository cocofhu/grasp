package link

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/libp2p/go-yamux/v5"
)

// Use the actual stream handshake on an in-memory Runner transport. The
// caller controls ownership independently of either end of the transport.
func openMemoryService(t *testing.T, r *Registry, binding string, open OpenRequest, current func(context.Context) bool) (net.Conn, net.Conn) {
	t.Helper()
	runner := registerMemoryRunner(t, r, binding, open.Connection, current)
	return requestMemoryService(t, r, binding, open, runner)
}

func registerMemoryRunner(t *testing.T, r *Registry, binding, generation string, current func(context.Context) bool) *yamux.Session {
	t.Helper()
	left, right := net.Pipe()
	holder, err := yamux.Client(left, config(), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = holder.Close() })
	runner, err := yamux.Server(right, config(), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = runner.Close() })
	conn := &Connection{peer: holder, closeSocket: left.Close}
	if !r.Install(binding, conn, generation, current) {
		t.Fatal("registration declined")
	}
	t.Cleanup(func() { r.Remove(binding, conn) })
	return runner
}

func requestMemoryService(t *testing.T, r *Registry, binding string, open OpenRequest, runner *yamux.Session) (net.Conn, net.Conn) {
	t.Helper()
	accepted := make(chan net.Conn, 1)
	go func() {
		defer close(accepted)
		c, err := runner.Accept()
		if err != nil {
			return
		}
		err = ServeService(c, func(got OpenRequest) (func(net.Conn), func(), error) {
			if got != open {
				return nil, nil, ErrService
			}
			return func(c net.Conn) { accepted <- c }, nil, nil
		})
		if err != nil {
			_ = c.Close()
		}
	}()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	stream, err := r.Request(ctx, binding, open)
	if err != nil {
		t.Fatal(err)
	}
	peer, ok := <-accepted
	if !ok {
		t.Fatal("Runner did not accept the expected service and operation")
	}
	deadline := time.Now().Add(3 * time.Second)
	_ = stream.SetDeadline(deadline)
	_ = peer.SetDeadline(deadline)
	return stream, peer
}

func sessionMessage(payload string) string {
	frame := clientFrame(0x81, len(payload))
	offset := len(frame) - len(payload)
	for i := range len(payload) {
		frame[offset+i] = payload[i] ^ frame[offset-4+i%4]
	}
	return string(frame)
}

func TestSessionHandoff(t *testing.T) {
	for _, next := range []string{"same-launch", "new-launch"} {
		t.Run(next, func(t *testing.T) {
			var a, b Registry
			first := OpenRequest{Target: Target{Service: Session}, Operation: rand.Text(), Connection: rand.Text()}
			owner := first.Connection
			old, worker := openMemoryService(t, &a, "same-launch", first, func(ctx context.Context) bool {
				return ctx.Err() == nil && owner == first.Connection
			})
			started := sessionUpgrade + sessionMessage(`{"op":"chat","opId":"g-started"}`)
			if _, err := io.WriteString(old, started); err != nil {
				t.Fatal(err)
			}

			// B takes the lease while A and its established stream are still live.
			second := first
			second.Connection = rand.Text()
			owner = second.Connection
			fresh, successor := openMemoryService(t, &b, next, second, func(ctx context.Context) bool {
				return ctx.Err() == nil && owner == second.Connection
			})
			if n, err := io.WriteString(old, sessionMessage(`{"op":"chat","opId":"g-late"}`)); n != 0 || !errors.Is(err, ErrOffline) {
				t.Errorf("old stream accepted %d bytes after handoff: %v", n, err)
			}
			checkSessionBytes(t, old, worker, started)
			if _, err := io.WriteString(fresh, sessionUpgrade); err != nil {
				t.Fatal(err)
			}
			checkSessionBytes(t, fresh, successor, sessionUpgrade)
		})
	}
}

func checkSessionBytes(t *testing.T, stream, peer net.Conn, want string) {
	t.Helper()
	writer, ok := stream.(interface{ CloseWrite() error })
	if !ok {
		t.Fatal("session lost half-close support")
	}
	if err := writer.CloseWrite(); err != nil {
		t.Fatal(err)
	}
	if got, err := io.ReadAll(peer); err != nil || string(got) != want {
		t.Fatalf("received %q, want %q: %v", got, want, err)
	}
	if _, err := peer.Write([]byte{1}); err != nil {
		t.Fatal(err)
	}
	var reply [1]byte
	if _, err := io.ReadFull(stream, reply[:]); err != nil || reply[0] != 1 {
		t.Fatalf("in-flight reply lost: %v", err)
	}
}

func TestSessionPinsLocalGeneration(t *testing.T) {
	var r Registry
	current := func(context.Context) bool { return true }
	open := OpenRequest{Target: Target{Service: Session}, Operation: rand.Text(), Connection: rand.Text()}
	old, _ := openMemoryService(t, &r, "launch", open, current)
	open.Connection = rand.Text()
	fresh, worker := openMemoryService(t, &r, "launch", open, current)
	if n, err := io.WriteString(old, sessionCommand); n != 0 || !errors.Is(err, ErrOffline) {
		t.Fatalf("old stream used the new registration: %d bytes, %v", n, err)
	}
	if _, err := io.WriteString(fresh, sessionUpgrade); err != nil {
		t.Fatal(err)
	}
	checkSessionBytes(t, fresh, worker, sessionUpgrade)
}

func TestSessionDrainDuringAdmission(t *testing.T) {
	var r Registry
	var draining bool
	open := OpenRequest{Target: Target{Service: Session}, Operation: rand.Text(), Connection: rand.Text()}
	stream, _ := openMemoryService(t, &r, "launch", open, func(context.Context) bool {
		// Drain can race the outstanding lookup even when the lease still matches.
		if draining {
			r.Close()
		}
		return true
	})
	draining = true
	if n, err := io.WriteString(stream, sessionCommand); n != 0 || !errors.Is(err, ErrOffline) {
		t.Fatalf("admitted during drain: %d bytes, %v", n, err)
	}
	if r.Install("launch", new(Connection), rand.Text(), func(context.Context) bool { return true }) {
		t.Fatal("accepted a registration after drain")
	}
}

func TestSessionRelayStopsOnOwnershipLoss(t *testing.T) {
	var r Registry
	var lost atomic.Bool
	open := OpenRequest{Target: Target{Service: Session}, Operation: rand.Text(), Connection: rand.Text()}
	stream, worker := openMemoryService(t, &r, "launch", open, func(context.Context) bool {
		return !lost.Load()
	})
	client, gateway := net.Pipe()
	defer func() { _ = client.Close() }()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	go Relay(ctx, gateway, stream)
	if _, err := io.WriteString(client, sessionUpgrade); err != nil {
		t.Fatal(err)
	}
	p := make([]byte, len(sessionUpgrade))
	if _, err := io.ReadFull(worker, p); err != nil || string(p) != sessionUpgrade {
		t.Fatalf("first command: %v %v", p, err)
	}
	lost.Store(true)
	if _, err := io.WriteString(client, sessionMessage(`{"op":"chat"}`)); err != nil {
		t.Fatal(err)
	}
	// Losing ownership may close the stream with EOF or reset it to release
	// a blocked writer. Neither termination may deliver any command bytes.
	if n, err := worker.Read(p); n != 0 || (err != io.EOF && !errors.Is(err, yamux.ErrStreamReset)) {
		t.Fatalf("expected no command bytes and EOF or stream reset, got %d bytes: %v", n, err)
	}
}

func TestBulkServicesDoNotRecheckWrites(t *testing.T) {
	for _, target := range []Target{{Service: IDE}, {Service: Terminal}, {Service: SSH}, {Service: Browser}, {Service: Desktop}, {Service: Application, Port: 8080}} {
		var r Registry
		checks := 0
		open := OpenRequest{Target: target, Operation: rand.Text(), Connection: rand.Text()}
		stream, peer := openMemoryService(t, &r, "launch", open, func(context.Context) bool {
			checks++
			return true
		})
		initial := checks
		for _, c := range []byte(sessionCommand) {
			if _, err := stream.Write([]byte{c}); err != nil {
				t.Fatal(err)
			}
		}
		checkSessionBytes(t, stream, peer, sessionCommand)
		if checks != initial {
			t.Fatalf("service %d performed %d extra checks", target.Service, checks-initial)
		}
	}
}
