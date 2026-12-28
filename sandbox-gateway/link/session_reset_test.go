package link

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"testing"
	"testing/synctest"

	"github.com/libp2p/go-yamux/v5"
)

func resetGuardedSession(t *testing.T, c net.Conn) {
	t.Helper()
	resetter, ok := c.(interface{ Reset() error })
	if !ok {
		t.Fatal("guarded session hides Reset")
	}
	if err := resetter.Reset(); err != nil {
		t.Fatal(err)
	}
}

func TestSessionResetAndEOF(t *testing.T) {
	var r Registry
	target, other := new(sessionSink), new(sessionSink)
	a := r.guardSession(target, "launch", "connection")
	b := r.guardSession(other, "launch", "connection")
	resetGuardedSession(t, a)
	if target.resets != 1 || target.halfCloses != 0 || other.resets != 0 {
		t.Fatal("reset did not reach only the target session")
	}
	peer := new(sessionSink)
	Relay(t.Context(), b, peer)
	if other.halfCloses != 1 || peer.halfCloses != 1 || other.resets != 0 || peer.resets != 0 {
		t.Fatal("ordinary EOF must half-close both directions without a reset")
	}
}

func TestSessionResetReleasesBlockedWriters(t *testing.T) {
	checkResetReleasesBlockedWriters(t, Session, rand.Text(), sessionUpgrade)
}

func TestTurnResetReleasesBlockedWriters(t *testing.T) {
	op := TurnOperation("blocked")
	checkResetReleasesBlockedWriters(t, Turn, op, turnUpgrade(TurnStartPath, op))
}

func checkResetReleasesBlockedWriters(t *testing.T, service Service, op, upgrade string) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		var r Registry
		open := OpenRequest{Target: Target{Service: service}, Operation: op, Connection: rand.Text()}
		runner := registerMemoryRunner(t, &r, "launch", open.Connection, func(context.Context) bool { return true })
		session, worker := requestMemoryService(t, &r, "launch", open, runner)
		open.Service, open.Operation = IDE, rand.Text()
		ide, editor := requestMemoryService(t, &r, "launch", open, runner)

		if _, err := io.WriteString(session, upgrade); err != nil {
			t.Fatal(err)
		}
		// Exhaust both windows. The holder is inside Write with its mutex
		// held, and the Runner is waiting for the holder to read a reply.
		payload := clientFrame(0x82, 2*int(config().MaxStreamWindowSize))
		done := make(chan error, 2)
		for _, c := range []net.Conn{session, worker} {
			go func() {
				_, err := c.Write(payload)
				done <- err
			}()
		}
		synctest.Wait()
		if len(done) != 0 {
			t.Fatal("expected both stream writers to be blocked")
		}
		resetGuardedSession(t, session)
		for range 2 {
			if err := <-done; !errors.Is(err, yamux.ErrStreamReset) {
				t.Fatalf("blocked write returned %v", err)
			}
		}
		if _, err := io.WriteString(ide, "echo"); err != nil {
			t.Fatal(err)
		}
		checkSessionBytes(t, ide, editor, "echo")
	})
}
