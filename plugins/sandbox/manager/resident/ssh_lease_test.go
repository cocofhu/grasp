package resident

import (
	"context"
	"errors"
	"net"
	"testing"
	"testing/synctest"
	"time"
)

// The pipe deadline can end the forward while a renewal is still blocked.
type pipeForward struct{ net.Conn }

func (p pipeForward) Limit(until time.Time) error { return p.SetDeadline(until) }

type fakeSSHLeases struct {
	owner    string
	renewals int
	releases int
	renew    func(context.Context) error
}

func (f *fakeSSHLeases) AcquireExternal(_ context.Context, _ uint, owner string, _ time.Duration) error {
	f.owner = owner
	return nil
}

func (f *fakeSSHLeases) RenewWorkspace(ctx context.Context, _ uint, owner string, _ time.Duration) error {
	if owner == "" || owner != f.owner {
		return errors.New("lease lost")
	}
	f.renewals++
	if f.renew != nil {
		return f.renew(ctx)
	}
	return nil
}

func (f *fakeSSHLeases) ReleaseWorkspace(ctx context.Context, _ uint, owner string) error {
	f.releases++
	if ctx.Err() != nil || owner != f.owner {
		return errors.New("invalid release")
	}
	f.owner = ""
	return nil
}

func (f *fakeSSHLeases) open(t *testing.T) (net.Conn, net.Conn, func()) {
	t.Helper()
	s := &Service{}
	forward, peer := net.Pipe()
	t.Cleanup(func() { _ = peer.Close() })
	ctx, cancel := context.WithCancel(t.Context())
	release, err := s.holdExternalSession(ctx, 1, f, pipeForward{forward}, workspaceLease)
	cancel() // Acquisition has its own deadline, independent of the session.
	if err != nil {
		t.Fatal(err)
	}
	if s.ExternalSessions(1) != 1 || f.owner == "" {
		t.Fatal("missing external lease")
	}
	t.Cleanup(func() {
		release()
		if s.ExternalSessions(1) != 0 || f.owner != "" || f.releases != 1 {
			t.Fatal("external lease was not released exactly once")
		}
	})
	return forward, peer, release
}

func TestSSHLeaseRenewal(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := &fakeSSHLeases{}
		forward, peer, release := f.open(t)
		time.Sleep(workspaceLease + time.Second)
		synctest.Wait()
		if f.renewals != 3 {
			t.Fatalf("renewals = %d", f.renewals)
		}
		go func() { _, _ = peer.Write([]byte("x")) }()
		if _, err := forward.Read(make([]byte, 1)); err != nil {
			t.Fatalf("renewed forward: %v", err)
		}
		release()
		if _, err := forward.Write(nil); err == nil {
			t.Fatal("released forward is still open")
		}
	})
}

func TestSSHLeaseRenewalTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := &fakeSSHLeases{renew: func(ctx context.Context) error {
			<-ctx.Done()
			return ctx.Err()
		}}
		forward, _, _ := f.open(t)
		assertForwardEnds(t, forward, 2*workspaceLease/3)
	})
}

func TestSSHLeaseDeadlineWhileRenewalStalls(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		unblock := make(chan struct{})
		defer close(unblock)
		f := &fakeSSHLeases{renew: func(ctx context.Context) error {
			<-unblock
			return ctx.Err()
		}}
		forward, _, _ := f.open(t)
		assertForwardEnds(t, forward, 3*workspaceLease/4)
	})
}

func assertForwardEnds(t *testing.T, forward net.Conn, want time.Duration) {
	t.Helper()
	start := time.Now()
	_, err := forward.Read(make([]byte, 1))
	if elapsed := time.Since(start); err == nil || elapsed != want {
		t.Fatalf("forward ended after %s, want %s, err=%v", elapsed, want, err)
	}
}
