package app

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestGitHubDeviceReplicaHandoff(t *testing.T) {
	ctx := t.Context()
	a, creds, gh, clock := newDeviceFlowFixture(t, "cid")
	b := NewGitHubDeviceFlowService(creds, func() string { return "cid" })
	b.SetBaseURLs(gh.server.URL, gh.server.URL)
	b.SetClock(clock.now)
	start, err := a.Start(ctx, "alice", "example", "")
	if err != nil {
		t.Fatal(err)
	}
	row, err := creds.rows.Device(ctx, "alice", githubDevice, start.SessionID)
	if err != nil || row.Payload == "" || strings.Contains(row.Payload, "secret-device-code") {
		t.Fatalf("expected encrypted request: %v", err)
	}
	gh.setToken(map[string]any{"error": "slow_down"})
	clock.add(5 * time.Second)
	if out, err := b.Poll(ctx, "alice", start.SessionID); err != nil || out.Interval != 10 {
		t.Fatalf("backoff: %v %v", out, err)
	}
	gh.setToken(successToken)
	clock.add(5 * time.Second)
	if out, err := a.Poll(ctx, "alice", start.SessionID); err != nil || out.Status != GitHubDevicePending || out.Interval != 10 {
		t.Fatalf("early poll: %v %v", out, err)
	}
	clock.add(5 * time.Second)
	if out, err := b.Poll(ctx, "alice", start.SessionID); err != nil || out.Status != GitHubDeviceAuthorized {
		t.Fatalf("poll: %v %v", out.Status, err)
	}
	if _, err := a.Poll(ctx, "alice", start.SessionID); !errors.Is(err, ErrGitHubDeviceSessionNotFound) {
		t.Fatal(err)
	}
}

func TestCodexDeviceReplicaRecoversAbandonedPoll(t *testing.T) {
	ctx := t.Context()
	f := newDeviceFixture(t)
	peer := newCodexDeviceFlowService(f.creds, f.client, f.svc.verify)
	peer.now = f.svc.now
	start, err := f.svc.Start(ctx, "alice", "example", "")
	if err != nil {
		t.Fatal(err)
	}
	f.advance(3 * time.Second)
	abandoned, err := f.creds.claimDevice(ctx, "alice", codexDevice, start.SessionID, f.clock, ErrCodexDeviceSessionNotFound)
	if err != nil || !abandoned.claimed {
		t.Fatal("expected lease", err)
	}
	f.advance(deviceLease)
	if out, err := peer.Poll(ctx, "alice", start.SessionID); err != nil || out.Status != CodexDevicePending || f.client.polls != 1 {
		t.Fatalf("takeover: %v %v", out, err)
	}
	if err := f.creds.finishDevice(ctx, abandoned, f.clock, true); !errors.Is(err, ErrCodexDeviceSessionNotFound) {
		t.Fatal("stale poll consumed session", err)
	}
	f.advance(3 * time.Second)
	f.client.results = []deviceResult{{tokens: deviceTokens(t), authorized: true}}
	if out, err := peer.Poll(ctx, "alice", start.SessionID); err != nil || out.Status != CodexDeviceSuccess {
		t.Fatalf("poll: %v %v", out.Status, err)
	}
	if ids, err := f.creds.ListCodexLoginIDs(); err != nil || len(ids) != 1 {
		t.Fatalf("saved %d credentials: %v", len(ids), err)
	}
}
