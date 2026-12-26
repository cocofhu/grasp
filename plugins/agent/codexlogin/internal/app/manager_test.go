package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/agent/codexlogin/codexlogintest"
	credential "github.com/cocofhu/grasp/plugins/agent/credentials"
	credentialapi "github.com/cocofhu/grasp/plugins/agent/credentials/api"
	"github.com/cocofhu/grasp/plugins/agent/credentials/api/codexoauth"
	"github.com/cocofhu/grasp/plugins/agent/credentials/credentialtest"
	"github.com/cocofhu/grasp/plugins/agent/lifecycle"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig"
	"github.com/cocofhu/grasp/plugins/agent/settings"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

type codexMgrFixture struct {
	db       *gorm.DB
	creds    *credential.Service
	notifier *recordingNotifier
	m        *CodexLoginManager
	api      *codexlogintest.TokenEndpoint
	id       string
}

func newCredentialFixture(t *testing.T) (*gorm.DB, *credential.Service) {
	t.Helper()
	credentialtest.SetKey(t)
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "svc.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = database.Close(db) })
	removal := lifecycle.NewCredentialRemoval(db, credential.NewRemoval(db), modelconfig.DeleteConnectionsForCredential)
	return db, credential.New(db, removal.RemoveCredential)
}

func newCodexMgrFixture(t *testing.T, access string) *codexMgrFixture {
	t.Helper()
	db, creds := newCredentialFixture(t)
	api := codexlogintest.NewTokenEndpoint(t)
	view, err := creds.Create(credentialapi.CredentialInput{Purpose: "tool_auth", ToolID: "codex", Type: "ai", Provider: "codex", Name: "Codex", Value: credentialtest.CodexLogin(t, access, "rt-0")})
	if err != nil {
		t.Fatal(err)
	}
	notifier := &recordingNotifier{}
	m := NewCodexLoginManager(creds, settings.CodexLoginConfig{AuthBaseURL: api.URL, CheckInterval: "1h"})
	if err := m.Connect(notifier); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Stop)
	return &codexMgrFixture{db: db, creds: creds, notifier: notifier, m: m, api: api, id: view.ID}
}

func (fx *codexMgrFixture) stored(t *testing.T) *codexoauth.AuthFile {
	t.Helper()
	login, err := fx.creds.ReadCodexLogin(fx.id)
	if err != nil {
		t.Fatal(err)
	}
	auth, err := codexoauth.ParseAuthFile(login.Body)
	if err != nil {
		t.Fatal(err)
	}
	return auth
}

func TestCodexLoginManagerScheduledRenewalRefreshesAndNotifiesOnce(t *testing.T) {
	fx := newCodexMgrFixture(t, credentialtest.CodexAccess(0, time.Now().Add(240*time.Hour)))
	if fx.api.Calls() != 0 {
		t.Fatal("a fresh login must not be renewed")
	}
	// Ten days left: nothing is due.
	fx.m.Tick(context.Background())
	if fx.api.Calls() != 0 {
		t.Fatal("tick renewed a login that is not due")
	}
	// Forty hours left, inside the 96h lead.
	later := func() time.Time { return time.Now().Add(200 * time.Hour) }
	fx.m.now = later
	fx.api.Set(func(f *codexlogintest.TokenReply) { f.Delay, f.Now = 50*time.Millisecond, later })
	var wg sync.WaitGroup
	for range 10 {
		wg.Add(2)
		go func() { defer wg.Done(); fx.m.Tick(context.Background()) }()
		go func() {
			defer wg.Done()
			if _, err := fx.m.EnsureFresh(context.Background(), fx.id); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	// A caller arriving after the renewal finished sees a fresh login.
	if _, err := fx.m.EnsureFresh(context.Background(), fx.id); err != nil {
		t.Fatal(err)
	}
	if n := fx.api.Calls(); n != 1 {
		t.Fatalf("refresh requests = %d, want 1", n)
	}
	auth := fx.stored(t)
	if auth.RefreshToken() != "rt-1" || !fx.api.UsedRefreshToken(0, "rt-0") {
		t.Fatal("unexpected rotation of the initial refresh token")
	}
	fx.notifier.check(t, fx.id, auth.AccessToken())
	info := fx.m.Status(fx.id)
	if info == nil || info.Status != credentialapi.CodexLoginOK || info.Email != "dev@example.com" || info.LastRefresh == nil {
		t.Fatalf("status %+v", info)
	}
}

func TestCodexLoginManagerConcurrentRefusalsRefreshOnce(t *testing.T) {
	stale := credentialtest.CodexAccess(0, time.Now().Add(240*time.Hour))
	fx := newCodexMgrFixture(t, stale)
	fx.api.Set(func(f *codexlogintest.TokenReply) { f.Delay = 50 * time.Millisecond })
	var wg sync.WaitGroup
	for range 5 {
		wg.Go(func() {
			if _, err := fx.m.ForceRefresh(t.Context(), fx.id, codexoauth.TokenFingerprint(stale)); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if n := fx.api.Calls(); n != 1 {
		t.Fatalf("refresh requests = %d, want 1", n)
	}
	auth := fx.stored(t)
	// A late refusal with the old token gets the stored copy, no new request.
	out, err := fx.m.ForceRefresh(context.Background(), fx.id, codexoauth.TokenFingerprint(stale))
	if err != nil || fx.api.Calls() != 1 {
		t.Fatalf("late refusal: %v calls=%d", err, fx.api.Calls())
	}
	codexlogintest.AssertSandboxCopy(t, out, auth.AccessToken())
	fx.notifier.check(t, fx.id, auth.AccessToken())
}

func TestCodexLoginManagerTerminalFailureNeedsRelogin(t *testing.T) {
	fx := newCodexMgrFixture(t, credentialtest.CodexAccess(0, time.Now().Add(240*time.Hour)))
	fx.api.Set(func(f *codexlogintest.TokenReply) {
		f.Status, f.Body = http.StatusBadRequest, `{"error":{"code":"refresh_token_reused","message":"Your refresh token has already been used"}}`
	})
	_, err := fx.m.ForceRefresh(context.Background(), fx.id, "")
	if !errors.Is(err, codexoauth.ErrLoginRejected) || !codexoauth.IsAuthRejectionText(err.Error()) {
		t.Fatalf("terminal failure must be a login rejection: %v", err)
	}
	if strings.Contains(err.Error(), "rt-0") {
		t.Fatal("error leaked the refresh token")
	}
	if st := fx.m.Status(fx.id).Status; st != credentialapi.CodexLoginNeedsRelogin {
		t.Fatalf("status %q", st)
	}
	// No loop: neither the scheduler nor another refusal calls OpenAI again.
	fx.m.now = func() time.Time { return time.Now().Add(200 * time.Hour) }
	fx.m.Tick(context.Background())
	if _, err := fx.m.ForceRefresh(context.Background(), fx.id, ""); !errors.Is(err, codexoauth.ErrLoginRejected) {
		t.Fatal(err)
	}
	if fx.api.Calls() != 1 {
		t.Fatalf("calls = %d after a terminal failure", fx.api.Calls())
	}
	// The access token still works for a while: new sandboxes get it.
	if _, err := fx.m.EnsureFresh(context.Background(), fx.id); err != nil {
		t.Fatalf("unexpired login must still be served: %v", err)
	}
	fx.m.now = func() time.Time { return time.Now().Add(300 * time.Hour) }
	for range 3 {
		if _, err := fx.m.EnsureFresh(context.Background(), fx.id); !errors.Is(err, codexoauth.ErrLoginRejected) {
			t.Fatalf("expired login after terminal failure: %v", err)
		}
	}
	fx.notifier.check(t, fx.id)
	if n := fx.api.Calls(); n != 1 {
		t.Fatalf("calls = %d after the access token expired, want 1", n)
	}
	// A new paste resets the state and is pushed to running sandboxes.
	fx.m.now = time.Now
	fresh := credentialtest.CodexAccess(99, time.Now().Add(240*time.Hour))
	if _, err := fx.creds.Update(fx.id, credentialapi.CredentialInput{Value: credentialtest.CodexLogin(t, fresh, "rt-new")}); err != nil {
		t.Fatal(err)
	}
	fx.m.bg.Wait()
	if st := fx.m.Status(fx.id).Status; st != credentialapi.CodexLoginOK {
		t.Fatalf("status after re-login %q", st)
	}
	fx.notifier.check(t, fx.id, fresh)
}

func TestCodexLoginManagerTransientFailureBacksOff(t *testing.T) {
	fx := newCodexMgrFixture(t, credentialtest.CodexAccess(0, time.Now().Add(240*time.Hour)))
	base := time.Now().Add(200 * time.Hour)
	fx.m.now = func() time.Time { return base }
	fx.api.Set(func(f *codexlogintest.TokenReply) { f.Status, f.Body = http.StatusBadGateway, "upstream down" })
	fx.m.Tick(context.Background())
	if st := fx.m.Status(fx.id).Status; st != credentialapi.CodexLoginNetworkError || fx.api.Calls() != 1 {
		t.Fatalf("status %q calls %d", st, fx.api.Calls())
	}
	fx.m.Tick(context.Background())
	if fx.api.Calls() != 1 {
		t.Fatal("tick ignored the backoff")
	}
	// Still valid: a new sandbox gets the current login without waiting.
	if _, err := fx.m.EnsureFresh(context.Background(), fx.id); err != nil || fx.api.Calls() != 1 {
		t.Fatalf("ensure during backoff: %v calls=%d", err, fx.api.Calls())
	}
	fx.api.Set(func(f *codexlogintest.TokenReply) { f.Status = 0 })
	fx.m.now = func() time.Time { return base.Add(2 * time.Minute) }
	fx.m.Tick(context.Background())
	if st := fx.m.Status(fx.id).Status; st != credentialapi.CodexLoginOK || fx.api.Calls() != 2 {
		t.Fatalf("after backoff: status %q calls %d", st, fx.api.Calls())
	}
	// An expired login whose renewal fails reports the failure.
	fx.api.Set(func(f *codexlogintest.TokenReply) { f.Status = http.StatusServiceUnavailable })
	fx.m.now = func() time.Time { return base.Add(1000 * time.Hour) }
	if _, err := fx.m.EnsureFresh(context.Background(), fx.id); err == nil || errors.Is(err, codexoauth.ErrLoginRejected) {
		t.Fatalf("expired login with a transient failure: %v", err)
	}
}

func TestCodexLoginManagerKeepsRefreshTokenWhenNotRotated(t *testing.T) {
	fx := newCodexMgrFixture(t, credentialtest.CodexAccess(0, time.Now().Add(time.Hour)))
	fx.api.Set(func(f *codexlogintest.TokenReply) { f.NoRotation = true })
	if _, err := fx.m.EnsureFresh(context.Background(), fx.id); err != nil {
		t.Fatal(err)
	}
	if rt := fx.stored(t).RefreshToken(); rt != "rt-0" {
		t.Fatal("unrotated refresh token changed")
	}
}

func TestCodexLoginManagerUserReloginWinsOverRenewal(t *testing.T) {
	fx := newCodexMgrFixture(t, credentialtest.CodexAccess(0, time.Now().Add(time.Hour)))
	user := credentialtest.CodexAccess(42, time.Now().Add(240*time.Hour))
	fx.api.Set(func(f *codexlogintest.TokenReply) {
		f.BeforeReply = func() {
			if _, err := fx.creds.Update(fx.id, credentialapi.CredentialInput{Value: credentialtest.CodexLogin(t, user, "rt-user")}); err != nil {
				t.Error(err)
			}
		}
	})
	out, err := fx.m.ForceRefresh(context.Background(), fx.id, "")
	if err != nil {
		t.Fatal(err)
	}
	codexlogintest.AssertSandboxCopy(t, out, user)
	if auth := fx.stored(t); auth.RefreshToken() != "rt-user" || auth.AccessToken() != user {
		t.Fatal("renewal overwrote the user's new login")
	}
}

type storedLoginResult struct {
	CredentialLogins
	login credentialapi.StoredCodexLogin
	err   error
}

func (s storedLoginResult) ReadCodexLogin(string) (credentialapi.StoredCodexLogin, error) {
	return s.login, s.err
}

func TestCodexLoginManagerInvalidStoredLogin(t *testing.T) {
	fx := newCodexMgrFixture(t, credentialtest.CodexAccess(0, time.Now().Add(240*time.Hour)))
	fx.m.creds = storedLoginResult{CredentialLogins: fx.creds, login: credentialapi.StoredCodexLogin{Body: "invalid JSON"}}
	if info := fx.m.Status(fx.id); info == nil || info.Status != credentialapi.CodexLoginNeedsRelogin {
		t.Fatal("malformed login should require re-login")
	}
	if out, err := fx.m.EnsureFresh(context.Background(), fx.id); out != "" || !errors.Is(err, codexoauth.ErrLoginRejected) {
		t.Fatal("malformed login reached the sandbox")
	}
	fx.m.Tick(context.Background())
	if _, err := fx.m.ForceRefresh(context.Background(), fx.id, ""); !errors.Is(err, codexoauth.ErrLoginRejected) {
		t.Fatalf("expected rejection for malformed login, got %v", err)
	}
	if fx.api.Calls() != 0 {
		t.Fatal("malformed login reached the renewal endpoint")
	}
}

func TestCodexLoginManagerStoreOutage(t *testing.T) {
	fx := newCodexMgrFixture(t, credentialtest.CodexAccess(0, time.Now().Add(240*time.Hour)))
	unavailable := errors.New("store unavailable")
	fx.m.creds = storedLoginResult{CredentialLogins: fx.creds, err: unavailable}
	fx.m.CodexLoginSaved(fx.id)
	fx.m.bg.Wait()
	if _, err := fx.m.EnsureFresh(context.Background(), fx.id); !errors.Is(err, unavailable) {
		t.Fatalf("expected the storage error, got %v", err)
	}
	fx.notifier.check(t, fx.id)
	if fx.api.Calls() != 0 {
		t.Fatal("a failed read must leave the running sandbox unchanged")
	}
}

func TestCodexLoginManagerGoneCredential(t *testing.T) {
	fx := newCodexMgrFixture(t, credentialtest.CodexAccess(0, time.Now().Add(240*time.Hour)))
	if err := fx.creds.Revoke(fx.id); err != nil {
		t.Fatal(err)
	}
	fx.m.Tick(t.Context())
	if out, err := fx.m.EnsureFresh(t.Context(), fx.id); out != "" || !errors.Is(err, codexoauth.ErrLoginRejected) {
		t.Fatal("revoked login must not be re-installed")
	}
	if len(fx.notifier.forgotten) != 1 || fx.notifier.forgotten[0] != fx.id {
		t.Fatal("revocation must forget only the affected login once")
	}
	if _, err := fx.m.ForceRefresh(context.Background(), fx.id, ""); !errors.Is(err, codexoauth.ErrLoginRejected) {
		t.Fatal(err)
	}
	if fx.m.Status(fx.id) != nil {
		t.Fatal("revoked login has no status")
	}
	fx.notifier.check(t, fx.id)
	if fx.api.Calls() != 0 {
		t.Fatal("revoked login was renewed or pushed")
	}
}

func TestCodexLoginManagerListShowsStatusWithoutTokens(t *testing.T) {
	fx := newCodexMgrFixture(t, credentialtest.CodexAccess(0, time.Now().Add(240*time.Hour)))
	list, err := fx.creds.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].CodexLogin == nil || list[0].CodexLogin.Email != "dev@example.com" || list[0].CodexLogin.Status != credentialapi.CodexLoginOK {
		t.Fatal("list did not show the expected login status")
	}
	blob, _ := json.Marshal(list)
	if strings.Contains(string(blob), "rt-0") || strings.Contains(string(blob), "access_token") {
		t.Fatal("list leaked a token")
	}
}

func TestCodexLoginManagerLoopAndDefaults(t *testing.T) {
	_, creds := newCredentialFixture(t)
	m := NewCodexLoginManager(creds, settings.CodexLoginConfig{})
	if err := m.Connect(nil); err == nil {
		t.Fatal("accepted a missing login notifier")
	}
	if err := m.Connect(&recordingNotifier{}); err != nil {
		t.Fatal(err)
	}
	if m.lead != 96*time.Hour || m.interval != 10*time.Minute {
		t.Fatalf("defaults lead=%v interval=%v", m.lead, m.interval)
	}
	m.Start(context.Background())
	m.Stop()

	fx := newCodexMgrFixture(t, credentialtest.CodexAccess(0, time.Now().Add(time.Hour)))
	fx.m.interval = 10 * time.Millisecond
	fx.m.Start(context.Background())
	deadline := time.Now().Add(5 * time.Second)
	for fx.api.Calls() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	fx.m.Stop()
	if fx.api.Calls() != 1 {
		t.Fatalf("loop renewals = %d", fx.api.Calls())
	}
}

func TestCodexLoginManagerUnsavedRenewalIsRetried(t *testing.T) {
	fx := newCodexMgrFixture(t, credentialtest.CodexAccess(0, time.Now().Add(time.Hour)))
	prev, err := fx.creds.ReadCodexLogin(fx.id)
	if err != nil {
		t.Fatal(err)
	}
	renewed := credentialtest.CodexLogin(t, credentialtest.CodexAccess(7, time.Now().Add(240*time.Hour)), "rt-7")
	fx.m.mu.Lock()
	fx.m.unsaved[fx.id] = codexUnsaved{prev: prev, content: renewed}
	fx.m.mu.Unlock()
	// The unsaved login is what gets used until it is stored.
	if _, auth, err := fx.m.load(fx.id); err != nil || auth.RefreshToken() != "rt-7" {
		t.Fatalf("load must prefer the unsaved renewal: %v", err)
	}
	fx.m.retryUnsaved(context.Background())
	if rt := fx.stored(t).RefreshToken(); rt != "rt-7" {
		t.Fatal("pending login was not saved")
	}
	fx.m.mu.Lock()
	left := len(fx.m.unsaved)
	fx.m.mu.Unlock()
	if left != 0 {
		t.Fatal("saved renewal kept pending")
	}
}

func (fx *codexMgrFixture) setUnsaved(t *testing.T, access, refresh string) {
	t.Helper()
	prev, err := fx.creds.ReadCodexLogin(fx.id)
	if err != nil {
		t.Fatal(err)
	}
	fx.m.mu.Lock()
	fx.m.unsaved[fx.id] = codexUnsaved{prev: prev, content: credentialtest.CodexLogin(t, access, refresh)}
	fx.m.mu.Unlock()
}

func TestCodexLoginManagerRetryUnsavedDuringRenewalKeepsRotatedToken(t *testing.T) {
	fx := newCodexMgrFixture(t, credentialtest.CodexAccess(0, time.Now().Add(time.Hour)))
	stale := credentialtest.CodexAccess(7, time.Now().Add(240*time.Hour))
	fx.setUnsaved(t, stale, "rt-7")
	fx.api.Set(func(f *codexlogintest.TokenReply) { f.BeforeReply = func() { fx.m.retryUnsaved(context.Background()) } })
	out, err := fx.m.ForceRefresh(context.Background(), fx.id, codexoauth.TokenFingerprint(stale))
	if err != nil {
		t.Fatal(err)
	}
	auth := fx.stored(t)
	if auth.RefreshToken() != "rt-1" || !fx.api.UsedRefreshToken(0, "rt-7") {
		t.Fatal("renewal did not rotate the pending token")
	}
	codexlogintest.AssertSandboxCopy(t, out, auth.AccessToken())
	fx.m.mu.Lock()
	left := len(fx.m.unsaved)
	fx.m.mu.Unlock()
	if left != 0 {
		t.Fatal("stored renewal kept pending")
	}
}

func TestCodexLoginManagerRenewalWaitsForPendingSave(t *testing.T) {
	fx := newCodexMgrFixture(t, credentialtest.CodexAccess(0, time.Now().Add(240*time.Hour)))
	stale := credentialtest.CodexAccess(7, time.Now().Add(240*time.Hour))
	fx.setUnsaved(t, stale, "rt-7")
	release := make(chan struct{})
	fx.m.mu.Lock()
	saving := fx.m.startFlight(context.Background(), fx.id, true, func(context.Context) (string, error) {
		<-release
		fx.m.saveUnsaved(fx.id)
		return "", nil
	})
	fx.m.mu.Unlock()
	type result struct {
		out string
		err error
	}
	done := make(chan result, 1)
	go func() {
		out, err := fx.m.ForceRefresh(context.Background(), fx.id, codexoauth.TokenFingerprint(stale))
		done <- result{out, err}
	}()
	time.Sleep(20 * time.Millisecond)
	if fx.api.Calls() != 0 {
		t.Fatal("renewal ran while the pending save was in flight")
	}
	close(release)
	<-saving.done
	r := <-done
	if r.err != nil {
		t.Fatal(r.err)
	}
	auth := fx.stored(t)
	if fx.api.Calls() != 1 || auth.RefreshToken() != "rt-1" || !fx.api.UsedRefreshToken(0, "rt-7") {
		t.Fatalf("unexpected pending token rotation, calls=%d", fx.api.Calls())
	}
	codexlogintest.AssertSandboxCopy(t, r.out, auth.AccessToken())
}

func TestCodexLoginManagerRetryUnsavedSkipsWhenGone(t *testing.T) {
	fx := newCodexMgrFixture(t, credentialtest.CodexAccess(0, time.Now().Add(240*time.Hour)))
	fx.m.saveUnsaved(fx.id)
	if fx.stored(t).RefreshToken() != "rt-0" {
		t.Fatal("nothing pending must leave the login alone")
	}
}

func TestCodexLoginManagerSavedLoginPushedAfterRenewal(t *testing.T) {
	fx := newCodexMgrFixture(t, credentialtest.CodexAccess(0, time.Now().Add(240*time.Hour)))
	release := make(chan struct{})
	renewed := credentialtest.CodexAccess(5, time.Now().Add(240*time.Hour))
	fx.m.mu.Lock()
	f := fx.m.startFlight(context.Background(), fx.id, false, func(context.Context) (string, error) {
		<-release
		out := credentialtest.CodexLogin(t, renewed, "")
		fx.m.notify(fx.id, out)
		return out, nil
	})
	fx.m.mu.Unlock()
	user := credentialtest.CodexAccess(42, time.Now().Add(240*time.Hour))
	if _, err := fx.creds.Update(fx.id, credentialapi.CredentialInput{Value: credentialtest.CodexLogin(t, user, "rt-user")}); err != nil {
		t.Fatal(err)
	}
	close(release)
	<-f.done
	fx.m.bg.Wait()
	fx.notifier.check(t, fx.id, renewed, user)
}

func TestCodexErrSummary(t *testing.T) {
	if got := codexErrSummary(&codexoauth.Error{Status: 502}); got != "http 502" {
		t.Fatal(got)
	}
	if got := codexErrSummary(&codexoauth.Error{Code: "invalid_grant"}); got != "invalid_grant" {
		t.Fatal(got)
	}
	if got := codexErrSummary(errors.New("x")); got != "renewal failed" {
		t.Fatal(got)
	}
}
