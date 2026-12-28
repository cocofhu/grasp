package app

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/alicebob/miniredis/v2/server"
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/agent/credentials/api/codexoauth"
)

type fakeDeviceClient struct {
	mu        sync.Mutex
	startErr  error
	verify    string
	polls     int
	results   []deviceResult
	lastPoll  codexoauth.DeviceStart
	pollBlock chan struct{}
	started   chan struct{}
}

type deviceResult struct {
	tokens     codexoauth.Tokens
	authorized bool
	err        error
}

func (f *fakeDeviceClient) StartDevice(context.Context) (codexoauth.DeviceStart, error) {
	if f.startErr != nil {
		return codexoauth.DeviceStart{}, f.startErr
	}
	return codexoauth.DeviceStart{DeviceAuthID: "dev-secret", UserCode: "ABCD-1234", VerificationURL: f.verify, Interval: time.Second, ExpiresIn: 15 * time.Minute}, nil
}

func (f *fakeDeviceClient) PollDevice(_ context.Context, d codexoauth.DeviceStart) (codexoauth.Tokens, bool, error) {
	if f.pollBlock != nil {
		close(f.started)
		<-f.pollBlock
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastPoll = d
	f.polls++
	if len(f.results) == 0 {
		return codexoauth.Tokens{}, false, nil
	}
	r := f.results[0]
	f.results = f.results[1:]
	return r.tokens, r.authorized, r.err
}

type deviceFixture struct {
	db     *gorm.DB
	redis  *miniredis.Miniredis
	svc    *CodexDeviceFlowService
	client *fakeDeviceClient
	creds  *CredentialService
	clock  time.Time
}

func newDeviceFixture(t *testing.T) *deviceFixture {
	t.Helper()
	setCredentialKey(t)
	db := newTestDB(t)
	creds := NewCredentialService(db, nil)
	cache := miniredis.RunT(t)
	connectDeviceTest(t, creds, "redis://"+cache.Addr())
	client := &fakeDeviceClient{}
	fx := &deviceFixture{db: db, redis: cache, client: client, creds: creds, clock: time.Now()}
	fx.svc = newCodexDeviceFlowService(creds, client, "https://auth.example/codex/device")
	fx.svc.now = func() time.Time { return fx.clock }
	return fx
}

func (fx *deviceFixture) advance(d time.Duration) { fx.clock = fx.clock.Add(d) }

func deviceTokens(t *testing.T) codexoauth.Tokens {
	return codexoauth.Tokens{IDToken: testIDToken(), AccessToken: testAccess(1, time.Now().Add(240*time.Hour)), RefreshToken: "rt-device"}
}

func TestCodexDeviceFlowCreatesCredential(t *testing.T) {
	fx := newDeviceFixture(t)
	start, err := fx.svc.Start(context.Background(), "alice", "ChatGPT", "")
	if err != nil {
		t.Fatal(err)
	}
	if start.UserCode != "ABCD-1234" || start.VerificationURI != "https://auth.example/codex/device" || start.Interval != 3 || start.ExpiresIn != 900 {
		t.Fatalf("start %+v", start)
	}
	// Too early: pending without contacting OpenAI.
	if out, err := fx.svc.Poll(context.Background(), "alice", start.SessionID); err != nil || out.Status != CodexDevicePending || fx.client.polls != 0 {
		t.Fatalf("early poll %+v %v", out, err)
	}
	// Another user cannot poll or cancel the session.
	if _, err := fx.svc.Poll(context.Background(), "mallory", start.SessionID); !errors.Is(err, ErrCodexDeviceSessionNotFound) {
		t.Fatalf("foreign poll: %v", err)
	}
	if err := fx.svc.Cancel(context.Background(), "mallory", start.SessionID); err != nil {
		t.Error(err)
	}
	fx.advance(3 * time.Second)
	if out, _ := fx.svc.Poll(context.Background(), "alice", start.SessionID); out.Status != CodexDevicePending || fx.client.polls != 1 {
		t.Fatalf("pending poll %+v", out)
	}
	if fx.client.lastPoll.DeviceAuthID != "dev-secret" {
		t.Fatal("device auth id not used")
	}
	fx.client.results = []deviceResult{{tokens: deviceTokens(t), authorized: true}}
	fx.advance(3 * time.Second)
	out, err := fx.svc.Poll(context.Background(), "alice", start.SessionID)
	if err != nil || out.Status != CodexDeviceSuccess || out.Credential == nil || out.Email != "dev@example.com" || out.Updated {
		t.Fatalf("success %+v %v", out, err)
	}
	login, err := fx.creds.ReadCodexLogin(out.Credential.ID)
	if err != nil {
		t.Fatal(err)
	}
	auth, err := codexoauth.ParseAuthFile(login.Body)
	if err != nil || auth.RefreshToken() != "rt-device" || auth.AuthMode() != "chatgpt" {
		t.Fatalf("stored login: %v", err)
	}
	if _, err := fx.svc.Poll(context.Background(), "alice", start.SessionID); !errors.Is(err, ErrCodexDeviceSessionNotFound) {
		t.Fatal("finished session must be gone")
	}
	// Same alias again is refused before asking OpenAI.
	if _, err := fx.svc.Start(context.Background(), "alice", "chatgpt", ""); !errors.Is(err, ErrCredentialAliasTaken) {
		t.Fatalf("alias: %v", err)
	}
	if _, err := fx.svc.Start(context.Background(), "alice", " ", ""); !errors.Is(err, ErrCredentialName) {
		t.Fatalf("name: %v", err)
	}
}

func TestCodexDeviceFlowReloginUpdatesCredential(t *testing.T) {
	fx := newDeviceFixture(t)
	old, err := fx.creds.Create(CredentialInput{Purpose: "tool_auth", ToolID: "codex", Type: "ai", Provider: "codex", Name: "Mine", Value: testCodexLogin(t, "old", "rt-old")})
	if err != nil {
		t.Fatal(err)
	}
	gh, err := fx.creds.Create(CredentialInput{Purpose: "custom", Type: "custom", Name: "Other", EnvKey: "OTHER_TOKEN", Value: "x"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fx.svc.Start(context.Background(), "alice", "", gh.ID); !errors.Is(err, ErrCodexDeviceTarget) {
		t.Fatalf("non-codex target: %v", err)
	}
	if _, err := fx.svc.Start(context.Background(), "alice", "", "missing"); !errors.Is(err, ErrCredentialNotFound) {
		t.Fatalf("missing target: %v", err)
	}
	start, err := fx.svc.Start(context.Background(), "alice", "ignored", old.ID)
	if err != nil {
		t.Fatal(err)
	}
	fx.client.results = []deviceResult{{tokens: deviceTokens(t), authorized: true}}
	fx.advance(3 * time.Second)
	out, err := fx.svc.Poll(context.Background(), "alice", start.SessionID)
	if err != nil || out.Status != CodexDeviceSuccess || !out.Updated || out.Credential.ID != old.ID || out.Credential.Name != "Mine" {
		t.Fatalf("relogin %+v %v", out, err)
	}
	login, _ := fx.creds.ReadCodexLogin(old.ID)
	if auth, _ := codexoauth.ParseAuthFile(login.Body); auth.RefreshToken() != "rt-device" {
		t.Fatal("relogin did not replace the login")
	}
	// The target removed meanwhile: credential_unavailable.
	start, _ = fx.svc.Start(context.Background(), "alice", "", old.ID)
	if err := fx.creds.Remove(old.ID); err != nil {
		t.Fatal(err)
	}
	fx.client.results = []deviceResult{{tokens: deviceTokens(t), authorized: true}}
	fx.advance(3 * time.Second)
	if out, _ := fx.svc.Poll(context.Background(), "alice", start.SessionID); out.Status != CodexDeviceError || out.Error != "credential_unavailable" {
		t.Fatalf("removed target %+v", out)
	}
}

func TestCodexDeviceFlowOutcomes(t *testing.T) {
	fx := newDeviceFixture(t)
	fx.client.startErr = codexoauth.ErrDeviceNotEnabled
	if _, err := fx.svc.Start(context.Background(), "alice", "A", ""); !errors.Is(err, ErrCodexDeviceNotEnabled) {
		t.Fatalf("not enabled: %v", err)
	}
	fx.client.startErr = errors.New("dial tcp: refused")
	if _, err := fx.svc.Start(context.Background(), "alice", "A", ""); err == nil {
		t.Fatal("network error must surface")
	}
	fx.client.startErr = nil

	cases := []struct {
		name   string
		result deviceResult
		status CodexDeviceStatus
		code   DeviceLoginError
	}{
		{"denied", deviceResult{err: &codexoauth.Error{Status: 400, Code: "access_denied"}}, CodexDeviceDenied, ""},
		{"expired", deviceResult{err: &codexoauth.Error{Status: 400, Code: "expired_token"}}, CodexDeviceExpired, ""},
		{"exchange", deviceResult{err: &codexoauth.Error{Status: 500}}, CodexDeviceError, "exchange_failed"},
		{"coded", deviceResult{err: &codexoauth.Error{Status: 400, Code: "invalid_request"}}, CodexDeviceError, "invalid_request"},
		{"no refresh", deviceResult{tokens: codexoauth.Tokens{AccessToken: "a"}, authorized: true}, CodexDeviceError, "invalid_response"},
	}
	for _, tc := range cases {
		start, err := fx.svc.Start(context.Background(), "alice", "A "+tc.name, "")
		if err != nil {
			t.Fatal(err)
		}
		fx.client.results = []deviceResult{tc.result}
		fx.advance(3 * time.Second)
		out, err := fx.svc.Poll(context.Background(), "alice", start.SessionID)
		if err != nil || out.Status != tc.status || out.Error != tc.code {
			t.Fatalf("%s: %+v %v", tc.name, out, err)
		}
	}
	// A network failure keeps the session pending.
	start, _ := fx.svc.Start(context.Background(), "alice", "net", "")
	fx.client.results = []deviceResult{{err: errors.New("timeout")}}
	fx.advance(3 * time.Second)
	if out, _ := fx.svc.Poll(context.Background(), "alice", start.SessionID); out.Status != CodexDevicePending {
		t.Fatalf("network failure %+v", out)
	}
	// Expiry.
	fx.advance(16 * time.Minute)
	if out, _ := fx.svc.Poll(context.Background(), "alice", start.SessionID); out.Status != CodexDeviceExpired {
		t.Fatalf("expired %+v", out)
	}
	// Cancel.
	start, _ = fx.svc.Start(context.Background(), "alice", "cancel", "")
	if err := fx.svc.Cancel(context.Background(), "alice", start.SessionID); err != nil {
		t.Error(err)
	}
	if _, err := fx.svc.Poll(context.Background(), "alice", start.SessionID); !errors.Is(err, ErrCodexDeviceSessionNotFound) {
		t.Fatal("cancelled session must be gone")
	}
}

func TestCodexDeviceFlowCancelDuringPollAndPrune(t *testing.T) {
	fx := newDeviceFixture(t)
	start, _ := fx.svc.Start(context.Background(), "alice", "A", "")
	fx.client.pollBlock = make(chan struct{})
	fx.client.started = make(chan struct{})
	fx.client.results = []deviceResult{{tokens: deviceTokens(t), authorized: true}}
	fx.advance(3 * time.Second)
	done := make(chan error, 1)
	go func() {
		_, err := fx.svc.Poll(context.Background(), "alice", start.SessionID)
		done <- err
	}()
	select {
	case <-fx.client.started:
	case <-time.After(5 * time.Second):
		t.Fatal("poll did not start")
	}
	peer := newCodexDeviceFlowService(fx.creds, fx.client, fx.svc.verify)
	peer.now = fx.svc.now
	if out, err := peer.Poll(context.Background(), "alice", start.SessionID); err != nil || out.Status != CodexDevicePending {
		t.Fatalf("concurrent poll %+v %v", out, err)
	}
	if err := peer.Cancel(context.Background(), "alice", start.SessionID); err != nil {
		t.Error(err)
	}
	close(fx.client.pollBlock)
	if err := <-done; !errors.Is(err, ErrCodexDeviceSessionNotFound) {
		t.Fatalf("cancelled during poll: %v", err)
	}
	if ids, _ := fx.creds.ListCodexLoginIDs(); len(ids) != 0 {
		t.Fatal("cancelled sign-in saved a credential")
	}
	fx.client.pollBlock = nil

	fx2 := newDeviceFixture(t)
	var sessions []string
	for i := range codexDeviceMaxPerOwner + 2 {
		fx2.advance(time.Second)
		start, err := fx2.svc.Start(context.Background(), "bob", "n"+string(rune('a'+i)), "")
		sessions = append(sessions, start.SessionID)
		if err != nil {
			t.Fatal(err)
		}
	}
	for i, id := range sessions {
		out, err := fx2.svc.Poll(t.Context(), "bob", id)
		if i < 2 && !errors.Is(err, ErrCodexDeviceSessionNotFound) || i >= 2 && (err != nil || out.Status != CodexDevicePending) {
			t.Fatalf("session %d: %v %v", i, out.Status, err)
		}
	}
	fx2.advance(time.Hour)
	fx2.redis.FastForward(time.Hour)
	if len(fx2.redis.Keys()) != 0 {
		t.Fatal("expired device data retained in Redis")
	}
	if _, err := fx2.svc.Start(t.Context(), "carol", "c", ""); err != nil {
		t.Fatal(err)
	}
	for _, id := range sessions {
		if _, err := fx2.svc.Poll(t.Context(), "bob", id); !errors.Is(err, ErrCodexDeviceSessionNotFound) {
			t.Fatalf("expired session not pruned: %v", err)
		}
	}
}

func TestNewCodexDeviceFlowService(t *testing.T) {
	svc := NewCodexDeviceFlowService(nil, "https://auth.example/")
	if svc.verify != "https://auth.example/codex/device" {
		t.Fatalf("verify %q", svc.verify)
	}
}

func TestCodexDeviceRedisExpiry(t *testing.T) {
	f := newDeviceFixture(t)
	ctx := t.Context()
	start, err := f.svc.Start(ctx, "alice", "example", "")
	if err != nil {
		t.Fatal(err)
	}
	f.advance(16 * time.Minute)
	f.redis.FastForward(16 * time.Minute)
	out, err := f.svc.Poll(ctx, "alice", start.SessionID)
	if err != nil || out.Status != CodexDeviceExpired {
		t.Fatalf("expected expired, got %q %v", out.Status, err)
	}
}

func TestCodexDeviceRedisDuringExchange(t *testing.T) {
	f := newDeviceFixture(t)
	ctx := t.Context()
	start, err := f.svc.Start(ctx, "alice", "example", "")
	if err != nil {
		t.Fatal(err)
	}
	f.advance(3 * time.Second)
	f.client.started = make(chan struct{})
	f.client.pollBlock = make(chan struct{})
	f.client.results = []deviceResult{{tokens: deviceTokens(t), authorized: true}}
	ch := make(chan error, 1)
	go func() { _, err := f.svc.Poll(ctx, "alice", start.SessionID); ch <- err }()
	<-f.client.started
	var failures atomic.Int32
	f.redis.Server().SetPreHook(func(peer *server.Peer, cmd string, _ ...string) bool {
		if cmd != "WATCH" || failures.Load() >= 2 {
			return false
		}
		failures.Add(1)
		peer.WriteError("LOADING Redis unavailable")
		return true
	})
	close(f.client.pollBlock)
	if err := <-ch; err != nil {
		t.Fatal(err)
	}
	f.client.pollBlock = nil
	f.advance(deviceLease + time.Second)
	_, err = f.svc.Poll(ctx, "alice", start.SessionID)
	ids, dbErr := f.creds.ListCodexLoginIDs()
	if failures.Load() != 2 || !errors.Is(err, ErrCodexDeviceSessionNotFound) || len(ids) != 1 || dbErr != nil || f.client.polls != 1 {
		t.Fatalf("after recovery: err=%v provider calls=%d saved=%d dbErr=%v", err, f.client.polls, len(ids), dbErr)
	}
}

func TestCodexDeviceSaveRecovery(t *testing.T) {
	f := newDeviceFixture(t)
	ctx := t.Context()
	start, err := f.svc.Start(ctx, "alice", "example", "")
	if err != nil {
		t.Fatal(err)
	}
	f.advance(3 * time.Second)
	f.client.results = []deviceResult{{tokens: deviceTokens(t), authorized: true}}
	var failed bool
	if err := f.db.Callback().Create().Before("gorm:create").Register("test:offline", func(tx *gorm.DB) {
		if !failed {
			failed = true
			_ = tx.AddError(errors.New("temporary database failure"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	out, err := f.svc.Poll(ctx, "alice", start.SessionID)
	if err != nil || out.Status != CodexDevicePending || !failed {
		t.Fatalf("expected retry: %v %v", out.Status, err)
	}
	for _, key := range f.redis.Keys() {
		body, err := f.redis.Get(key)
		if err != nil || strings.Contains(body, "rt-device") || strings.Contains(body, "dev-secret") {
			t.Fatal("unexpected Redis payload", err)
		}
	}
	other := NewCredentialService(f.db, nil)
	connectDeviceTest(t, other, "redis://"+f.redis.Addr())
	peer := newCodexDeviceFlowService(other, f.client, f.svc.verify)
	peer.now = f.svc.now
	f.advance(3 * time.Second)
	out, err = peer.Poll(ctx, "alice", start.SessionID)
	if err != nil || out.Status != CodexDeviceSuccess || f.client.polls != 1 {
		t.Fatalf("retry: %v %v provider calls=%d", out.Status, err, f.client.polls)
	}
	ids, err := other.ListCodexLoginIDs()
	if err != nil || len(ids) != 1 || len(f.redis.Keys()) != 0 {
		t.Fatalf("expected one credential and no remaining session: %v %v", len(ids), err)
	}
}
