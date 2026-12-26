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

	"github.com/cocofhu/grasp/plugins/agent-loop/codexlogin/codexlogintest"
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
			if fx.api.Calls() != 1 || strings.Count(logs.String(), "Codex login "+stage+" failed") != 1 || !strings.Contains(logs.String(), fx.id) {
				t.Fatalf("expected one refresh and one %s warning for the credential", stage)
			}
			for _, secret := range []string{initial, stored.AccessToken(), stored.RefreshToken(), stored.IDToken(), "rt-0"} {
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
