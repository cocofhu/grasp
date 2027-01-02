package app

import (
	"bytes"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/plugins/agent/codexlogin/codexlogintest"
	credentialapi "github.com/cocofhu/grasp/plugins/agent/credentials/api"
	"github.com/cocofhu/grasp/plugins/agent/credentials/api/codexoauth"
	"github.com/cocofhu/grasp/plugins/agent/credentials/credentialtest"
)

type notification struct {
	id, fingerprint string
}

type recordingNotifier struct {
	mu        sync.Mutex
	calls     []notification
	forgotten []string
	fail      bool
}

func (n *recordingNotifier) Broadcast(id, body string) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	call := notification{id: id}
	if auth, err := codexoauth.ParseAuthFile(body); err == nil && auth.RefreshToken() == "" && !strings.Contains(body, "rt-") {
		call.fingerprint = codexoauth.TokenFingerprint(auth.AccessToken())
	}
	n.calls = append(n.calls, call)
	if n.fail {
		// Simulate a transport that echoes the request in its error.
		return errors.New(body)
	}
	return nil
}

func (n *recordingNotifier) Forget(id string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.forgotten = append(n.forgotten, id)
}

func (n *recordingNotifier) check(t *testing.T, id string, access ...string) {
	t.Helper()
	n.mu.Lock()
	defer n.mu.Unlock()
	if len(n.calls) != len(access) {
		t.Fatalf("notification attempts = %d, want %d", len(n.calls), len(access))
	}
	for i, call := range n.calls {
		if call.id != id || call.fingerprint == "" || call.fingerprint != codexoauth.TokenFingerprint(access[i]) {
			t.Fatalf("notification %d had the wrong credential or an unsafe or stale copy", i)
		}
	}
}

func TestCodexLoginRevokedDuringRenewal(t *testing.T) {
	fx := newCodexMgrFixture(t, credentialtest.CodexAccess(0, time.Now().Add(time.Hour)))
	fx.api.Set(func(f *codexlogintest.TokenReply) {
		f.BeforeReply = func() {
			if err := fx.creds.Revoke(fx.id); err != nil {
				t.Error(err)
			}
		}
	})
	out, err := fx.m.EnsureFresh(t.Context(), fx.id)
	if out != "" || !errors.Is(err, codexoauth.ErrLoginRejected) || !errors.Is(err, credentialapi.ErrCredentialNotFound) {
		t.Fatal("a revoked login must not be returned after a conflicting save")
	}
	fx.m.Tick(t.Context())
	fx.notifier.check(t, fx.id)
	if fx.api.Calls() != 1 || len(fx.notifier.forgotten) != 1 || fx.notifier.forgotten[0] != fx.id {
		t.Fatal("expected exactly one refresh attempt and one invalidation of the revoked credential")
	}
}

func TestCodexLoginFailureLogs(t *testing.T) {
	for _, stage := range []string{"renewal", "notification"} {
		t.Run(stage, func(t *testing.T) {
			var logs bytes.Buffer
			previous := log.Logger
			log.Logger = zerolog.New(&logs)
			t.Cleanup(func() { log.Logger = previous })
			initial := credentialtest.CodexAccess(0, time.Now().Add(time.Hour))
			fx := newCodexMgrFixture(t, initial)
			if stage == "renewal" {
				fx.api.Set(func(reply *codexlogintest.TokenReply) {
					reply.Status = http.StatusBadGateway
					reply.Body = `{"error":"rt-0","error_description":"` + initial + `"}`
				})
			} else {
				fx.notifier.fail = true
			}
			fx.m.Tick(t.Context())
			fx.m.Tick(t.Context())
			stored := fx.stored(t)
			if fx.api.Calls() != 1 || strings.Count(logs.String(), "Codex login "+stage+" failed") != 1 || !strings.Contains(logs.String(), apperr.DiagnosticRef(fx.id)) {
				t.Fatalf("expected one refresh and one %s warning for the credential", stage)
			}
			for _, secret := range []string{fx.id, initial, stored.AccessToken(), stored.RefreshToken(), stored.IDToken(), "rt-0"} {
				if strings.Contains(logs.String(), secret) {
					t.Fatal("failure log exposed a credential")
				}
			}
			if stage == "renewal" {
				fx.notifier.check(t, fx.id)
				if stored.AccessToken() != initial || fx.m.Status(fx.id).Status != credentialapi.CodexLoginNetworkError {
					t.Fatal("failed renewal reported success")
				}
			} else {
				fx.notifier.check(t, fx.id, stored.AccessToken())
				if stored.AccessToken() == initial || stored.RefreshToken() != "rt-1" {
					t.Fatal("failed notification lost the saved rotation")
				}
			}
		})
	}
}

type afterLoginSave struct {
	CredentialLogins
	after func(string)
}

func (s afterLoginSave) SaveCodexLogin(prev credentialapi.StoredCodexLogin, body string) (uint64, error) {
	revision, err := s.CredentialLogins.SaveCodexLogin(prev, body)
	if err == nil {
		s.after(prev.ID)
	}
	return revision, err
}

func TestCodexLoginRevokedAfterSaveBeforeNotification(t *testing.T) {
	fx := newCodexMgrFixture(t, credentialtest.CodexAccess(0, time.Now().Add(time.Hour)))
	fx.m.creds = afterLoginSave{fx.creds, func(id string) {
		if err := fx.creds.Revoke(id); err != nil {
			t.Error(err)
		}
	}}
	fx.m.Tick(t.Context())
	if fx.api.Calls() != 1 || len(fx.notifier.forgotten) != 1 || fx.notifier.forgotten[0] != fx.id {
		t.Fatal("expected one renewal and one invalidation of the same login")
	}
	fx.notifier.check(t, fx.id)
	if fx.m.states[fx.id] != nil || len(fx.m.deliveries) != 0 {
		t.Fatal("the revoked renewal left live state behind")
	}
}

func TestCodexLoginReloginAfterSaveWins(t *testing.T) {
	fx := newCodexMgrFixture(t, credentialtest.CodexAccess(0, time.Now().Add(time.Hour)))
	fresh := credentialtest.CodexAccess(2, time.Now().Add(240*time.Hour))
	input := credentialapi.CredentialInput{Value: credentialtest.CodexLogin(t, fresh, "rt-user")}
	fx.m.creds = afterLoginSave{fx.creds, func(id string) {
		if err := fx.creds.Revoke(id); err != nil {
			t.Error(err)
		}
		if _, err := fx.creds.Update(id, input); err != nil {
			t.Error(err)
		}
	}}
	out, err := fx.m.EnsureFresh(t.Context(), fx.id)
	if err != nil {
		t.Fatal(err)
	}
	fx.m.bg.Wait()
	codexlogintest.AssertSandboxCopy(t, out, fresh)
	fx.notifier.check(t, fx.id, fresh)
	if fx.api.Calls() != 1 || len(fx.notifier.forgotten) != 1 || fx.notifier.forgotten[0] != fx.id {
		t.Fatal("expected one rotation and invalidation before re-login")
	}
}

type afterLoginRead struct {
	CredentialLogins
	after func(string)
}

func (s afterLoginRead) ReadCodexLogin(id string) (credentialapi.StoredCodexLogin, error) {
	login, err := s.CredentialLogins.ReadCodexLogin(id)
	if err == nil {
		s.after(id)
	}
	return login, err
}

func TestCodexLoginRevokedDuringReloginNotification(t *testing.T) {
	fx := newCodexMgrFixture(t, credentialtest.CodexAccess(0, time.Now().Add(240*time.Hour)))
	fx.m.creds = afterLoginRead{fx.creds, func(id string) {
		if err := fx.creds.Revoke(id); err != nil {
			t.Error(err)
		}
	}}
	signIn := func(n int) string {
		t.Helper()
		access := credentialtest.CodexAccess(n, time.Now().Add(240*time.Hour))
		if _, err := fx.creds.Update(fx.id, credentialapi.CredentialInput{Value: credentialtest.CodexLogin(t, access, "rt-user")}); err != nil {
			t.Fatal(err)
		}
		fx.m.bg.Wait()
		return access
	}
	signIn(1)
	if len(fx.notifier.forgotten) != 1 || fx.notifier.forgotten[0] != fx.id {
		t.Fatal("expected one invalidation during the background read")
	}
	fx.notifier.check(t, fx.id)
	fx.m.creds = fx.creds
	fresh := signIn(2)
	fx.notifier.check(t, fx.id, fresh)
	if fx.api.Calls() != 0 {
		t.Fatal("sign-in must not rotate the login")
	}
}
