package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/agent/credentials/api/crypto"
	auditapi "github.com/cocofhu/grasp/plugins/identity/audit/api"
	"github.com/cocofhu/grasp/plugins/storage/database"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
)

func connectDeviceTest(t *testing.T, c *CredentialService, url string) {
	t.Helper()
	if url == "" {
		url = "redis://" + miniredis.RunT(t).Addr()
	}
	closeRedis, err := c.ConnectDeviceRedis(t.Context(), url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = closeRedis(context.Background()) })
}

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
	row, err := creds.devices.Device(ctx, "alice", githubDevice, start.SessionID)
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

// Open a separate pool per node so a shared service, lock or connection cannot
// make concurrent polls appear serialized.
func TestDeviceIndependentReplicas(t *testing.T) {
	setCredentialKey(t)
	for _, driver := range []config.DatabaseDriver{databasetest.SQLiteDriver, config.DatabaseDriverPostgres, config.DatabaseDriverMySQL} {
		t.Run(string(driver), func(t *testing.T) {
			checkDeviceHandoff(t, driver)
		})
	}
}

func checkDeviceHandoff(t *testing.T, driver config.DatabaseDriver) {
	t.Helper()
	dir := t.TempDir()
	url := databasetest.RedisURL()
	if url == "" {
		url = "redis://" + miniredis.RunT(t).Addr()
	}
	cfg := config.DatabaseConfig{Driver: driver}
	switch driver {
	case config.DatabaseDriverPostgres:
		cfg.DSN = databasetest.PostgresDSN(t)
	case config.DatabaseDriverMySQL:
		cfg.DSN = databasetest.MySQLDSN(t)
	default:
		cfg = databasetest.SQLite(filepath.Join(dir, "device.db"))
	}
	ctx := t.Context()
	clock := &deviceClock{t: time.Now()}
	gh := newFakeGitHubOAuth(t)
	open := func() *GitHubDeviceFlowService {
		db, err := databasetest.OpenWithFiles(cfg, dir)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = database.Close(db) })
		creds := NewCredentialService(db, nil)
		connectDeviceTest(t, creds, url)
		if err := creds.BindSecretsKey(ctx); err != nil {
			t.Fatal(err)
		}
		svc := NewGitHubDeviceFlowService(creds, func() string { return "cid" })
		svc.SetBaseURLs(gh.server.URL, gh.server.URL)
		svc.SetClock(clock.now)
		return svc
	}
	nodes := []*GitHubDeviceFlowService{open(), open()}
	start, err := nodes[0].Start(ctx, "alice", "example", "")
	if err != nil {
		t.Fatal(err)
	}
	clock.add(5 * time.Second)
	const count = 16
	var polls sync.WaitGroup
	for i := range count {
		polls.Go(func() {
			out, err := nodes[i%2].Poll(ctx, "alice", start.SessionID)
			if err != nil || out.Status != GitHubDevicePending {
				t.Errorf("concurrent poll: %v %v", out.Status, err)
			}
		})
	}
	polls.Wait()
	if _, calls := gh.calls(); calls != 1 {
		t.Fatalf("provider polls: %d", calls)
	}
	gh.setToken(successToken)
	clock.add(5 * time.Second)
	if out, err := nodes[1].Poll(ctx, "alice", start.SessionID); err != nil || out.Status != GitHubDeviceAuthorized {
		t.Fatalf("handoff: %v %v", out.Status, err)
	}
}

type deviceRotationAudit struct{}

func (deviceRotationAudit) Append(context.Context, auditapi.Record) error { return nil }

func TestDeviceRotationRequiresNewLogin(t *testing.T) {
	ctx := t.Context()
	f := newDeviceFixture(t)
	if err := f.creds.BindSecretsKey(ctx); err != nil {
		t.Fatal(err)
	}
	current := os.Getenv(crypto.SecretsKeyEnv)
	start, err := f.svc.Start(ctx, "alice", "rotate", "")
	if err != nil {
		t.Fatal(err)
	}
	f.advance(3 * time.Second)
	setCredentialKey(t)
	next := os.Getenv(crypto.SecretsKeyEnv)
	if _, err := f.svc.Poll(ctx, "alice", start.SessionID); !errors.Is(err, crypto.ErrDecrypt) || f.client.polls != 0 {
		t.Fatalf("wrong key should not consume the pending request: %v", err)
	}
	t.Setenv(crypto.SecretsKeyEnv, current)
	if err := f.creds.RotateSecretsKey(ctx, current, next, deviceRotationAudit{}); err != nil {
		t.Fatal(err)
	}
	t.Setenv(crypto.SecretsKeyEnv, next)
	if err := f.creds.BindSecretsKey(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Poll(ctx, "alice", start.SessionID); !errors.Is(err, crypto.ErrDecrypt) || f.client.polls != 0 {
		t.Fatalf("old pending code was reused after rotation: %v", err)
	}
	start, err = f.svc.Start(ctx, "alice", "rotate", "")
	if err != nil {
		t.Fatal(err)
	}
	f.advance(3 * time.Second)
	f.client.results = []deviceResult{{tokens: deviceTokens(t), authorized: true}}
	if out, err := f.svc.Poll(ctx, "alice", start.SessionID); err != nil || out.Status != CodexDeviceSuccess {
		t.Fatalf("post-rotation login: %v %v", out.Status, err)
	}
}

func TestDeviceStartRequiresEncryption(t *testing.T) {
	ctx := t.Context()
	gh, _, _, _ := newDeviceFlowFixture(t, "cid")
	f := newDeviceFixture(t)
	t.Setenv(crypto.SecretsKeyEnv, "")
	if _, err := gh.Start(ctx, "alice", "git", ""); !errors.Is(err, crypto.ErrNoSecretsKey) {
		t.Fatalf("GitHub start without key: %v", err)
	}
	if _, err := f.svc.Start(ctx, "alice", "codex", ""); !errors.Is(err, crypto.ErrNoSecretsKey) {
		t.Fatalf("Codex start without key: %v", err)
	}
}

// The provider may answer after the user code expires. A different user
// starting a login must not prune an exchange that still holds a lease.
func TestDeviceExpiryDuringProviderPoll(t *testing.T) {
	f := newDeviceFixture(t)
	ctx := t.Context()
	start, err := f.svc.Start(ctx, "alice", "first", "")
	if err != nil {
		t.Fatal(err)
	}
	f.advance(time.Duration(start.ExpiresIn-1) * time.Second)
	f.client.started = make(chan struct{})
	f.client.pollBlock = make(chan struct{})
	f.client.results = []deviceResult{{tokens: deviceTokens(t), authorized: true}}
	done := make(chan error, 1)
	go func() {
		out, err := f.svc.Poll(ctx, "alice", start.SessionID)
		if err == nil && out.Status != CodexDeviceSuccess {
			err = errors.New("authorization not saved")
		}
		done <- err
	}()
	select {
	case <-f.client.started:
	case err := <-done:
		t.Fatal("poll returned early", err)
	case <-time.After(5 * time.Second):
		close(f.client.pollBlock)
		t.Fatal("provider not reached")
	}
	f.advance(2 * time.Second)
	_, err = f.svc.Start(ctx, "bob", "second", "")
	close(f.client.pollBlock)
	if pollErr := <-done; pollErr != nil || err != nil {
		t.Fatalf("poll: %v, start: %v", pollErr, err)
	}
}

func TestDeviceRecoverStagedGitHubLogin(t *testing.T) {
	for _, committed := range []bool{false, true} {
		ctx := t.Context()
		svc, creds, gh, clock := newDeviceFlowFixture(t, "cid")
		start, err := svc.Start(ctx, "alice", "example", "")
		if err != nil {
			t.Fatal(err)
		}
		clock.add(5 * time.Second)
		sess, err := creds.claimDevice(ctx, "alice", githubDevice, start.SessionID, clock.now(), ErrGitHubDeviceSessionNotFound)
		if err != nil || !sess.claimed {
			t.Fatal("claim", err)
		}
		result := deviceAuthorization{Token: "synthetic", Login: "octo", Scopes: []string{"repo"}}
		if err := creds.stageDevice(ctx, &sess, clock.now, result); err != nil {
			t.Fatal(err)
		}
		if committed {
			out := svc.save(ctx, &sess.request, result.Token, result.Login, result.Scopes)
			if out.Status != GitHubDeviceAuthorized {
				t.Fatal(out.Status)
			}
			if _, err := creds.Update(out.Credential.ID, CredentialInput{Name: "renamed"}); err != nil {
				t.Fatal(err)
			}
		}
		// Simulate a crash on either side of the SQL commit, before cleanup.
		clock.add(deviceLease + time.Second)
		peer := NewGitHubDeviceFlowService(creds, func() string { return "cid" })
		peer.SetClock(clock.now)
		peer.SetBaseURLs(gh.server.URL, gh.server.URL)
		out, err := peer.Poll(ctx, "alice", start.SessionID)
		if err != nil || out.Status != GitHubDeviceAuthorized || out.Credential.ID != sess.request.Result.NewID {
			t.Fatal("resume", out.Status, err)
		}
		if _, polls := gh.calls(); polls != 0 {
			t.Fatal("exchanged a consumed code")
		}
		if rows, err := creds.List(); err != nil || len(rows) != 1 {
			t.Fatal("expected one credential", len(rows), err)
		}
	}
}

func TestDeviceReloginCannotOverwriteNewerSecret(t *testing.T) {
	ctx := t.Context()
	svc, creds, gh, clock := newDeviceFlowFixture(t, "cid")
	old, err := creds.Create(CredentialInput{Purpose: "git", Provider: "github", Name: "team", Value: "old"})
	if err != nil {
		t.Fatal(err)
	}
	start, err := svc.Start(ctx, "alice", "", old.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := creds.Update(old.ID, CredentialInput{Value: "newer"}); err != nil {
		t.Fatal(err)
	}
	gh.setToken(successToken)
	clock.add(5 * time.Second)
	out, err := svc.Poll(ctx, "alice", start.SessionID)
	if err != nil || out.Error != DeviceLoginCredentialUnavailable {
		t.Fatal(out.Status, err)
	}
	if current, ok := creds.ResolveGitValue(old.ID); !ok || current.Secret != "newer" {
		t.Fatal("overwrote newer secret")
	}
}
