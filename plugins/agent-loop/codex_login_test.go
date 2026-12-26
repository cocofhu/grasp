package agentloop_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/kernel/registry"
	agentloop "github.com/cocofhu/grasp/plugins/agent-loop"
	"github.com/cocofhu/grasp/plugins/agent-loop/codexlogin/codexlogintest"
	"github.com/cocofhu/grasp/plugins/agent-loop/execution/session/sessiontest"
	credential "github.com/cocofhu/grasp/plugins/agent/credentials"
	credentialapi "github.com/cocofhu/grasp/plugins/agent/credentials/api"
	"github.com/cocofhu/grasp/plugins/agent/credentials/api/codexoauth"
	"github.com/cocofhu/grasp/plugins/agent/credentials/credentialtest"
	agent "github.com/cocofhu/grasp/plugins/agent/settings"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	sandboxops "github.com/cocofhu/grasp/plugins/sandbox/manager"
	"github.com/cocofhu/grasp/plugins/sandbox/runtime"
)

type codexPluginFixture struct {
	creds *credential.Service
	hub   *runtime.CodexLoginHub
	api   *codexlogintest.TokenEndpoint
	id    string
}

func newCodexPluginFixture(t *testing.T) *codexPluginFixture {
	t.Helper()
	credentialtest.SetKey(t)
	db := databasetest.TemporarySQLite(t)
	creds := credential.New(db, nil)
	access := credentialtest.CodexAccess(0, time.Now().Add(240*time.Hour))
	view, err := creds.Create(credentialapi.CredentialInput{
		Purpose: "tool_auth", ToolID: "codex", Type: "ai", Provider: "codex", Name: "Codex",
		Value: credentialtest.CodexLogin(t, access, "rt-0"),
	})
	if err != nil {
		t.Fatal(err)
	}
	hub := runtime.NewCodexLoginHub(nil)
	endpoint := codexlogintest.NewTokenEndpoint(t)
	host := registry.NewHost()
	stores := sessiontest.Stores(db, nil)
	_, err = registry.Register(host, "agent-loop", agentloop.Inputs{
		DB: db, ExecutionRecords: stores.Turns, ExecutionResidents: stores.Residents,
		Credentials: creds, Logins: hub, CodexLogin: agent.CodexLoginConfig{AuthBaseURL: endpoint.URL},
	}, agentloop.Register)
	if err != nil {
		t.Fatal(err)
	}
	if err := host.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := host.Stop(context.Background()); err != nil {
			t.Error(err)
		}
	})
	return &codexPluginFixture{creds: creds, hub: hub, api: endpoint, id: view.ID}
}

func (fx *codexPluginFixture) storedAccess(t *testing.T) string {
	t.Helper()
	stored, err := fx.creds.ReadCodexLogin(fx.id)
	if err != nil {
		t.Fatal(err)
	}
	auth, err := codexoauth.ParseAuthFile(stored.Body)
	if err != nil {
		t.Fatal(err)
	}
	return auth.AccessToken()
}

func TestCodexPluginNotifiesOnlyMatchingInstancesBeforePolling(t *testing.T) {
	fx := newCodexPluginFixture(t)
	rows, err := fx.creds.List()
	if err != nil || len(rows) != 1 || rows[0].ID != fx.id || rows[0].CodexLogin == nil || rows[0].CodexLogin.Status != credentialapi.CodexLoginOK {
		t.Fatal("credential hook did not report the login")
	}
	initial, version, err := fx.hub.Prepare(t.Context(), fx.id, "unused fallback")
	if err != nil || version == "" {
		t.Fatal("hub did not use the configured login source")
	}
	access := fx.storedAccess(t)
	codexlogintest.AssertSandboxCopy(t, initial, access)
	files := make([]*codexlogintest.SandboxFile, 5)
	for i := range files {
		files[i] = codexlogintest.NewSandboxFile(initial)
		file := &persistedCodexFile{SandboxFile: files[i], beforeWrite: func() error {
			stored, err := fx.creds.ReadCodexLogin(fx.id)
			if err != nil || stored.Revision != rows[0].SecretRevision+1 {
				t.Error("notification did not follow a successful save")
			}
			return err
		}}
		fx.hub.Register(fx.id, fmt.Sprintf("chat:%d", i), file, "/root/.codex/auth.json", version)
	}
	other := codexlogintest.NewSandboxFile("")
	fx.hub.Register("another", "chat:other", other, "/root/.codex/auth.json", "")
	v, fingerprint := fx.hub.Snapshot("chat:0")
	if v != version || fingerprint == access || fingerprint != codexoauth.TokenFingerprint(access) {
		t.Fatal("snapshot must identify the installed token without exposing it")
	}
	if !fx.hub.Recover(t.Context(), "chat:0", v, fingerprint) || fx.api.Calls() != 1 {
		t.Fatal("expected exactly one renewal")
	}
	renewed := fx.storedAccess(t)
	if renewed == access {
		t.Fatal("renewal did not change the login")
	}
	for i, file := range files {
		body, writes := file.Contents()
		if writes != 1 {
			t.Fatalf("chat %d got %d writes, want 1", i, writes)
		}
		codexlogintest.AssertSandboxCopy(t, body, renewed)
	}
	if _, writes := other.Contents(); writes != 0 {
		t.Fatal("other credential received a notification")
	}
	if err := fx.creds.Revoke(fx.id); err != nil {
		t.Fatal(err)
	}
	if err := fx.hub.BeforeTurn(t.Context(), "chat:0"); !errors.Is(err, codexoauth.ErrLoginRejected) {
		t.Fatal("hub reused a revoked login")
	}
	if _, writes := files[0].Contents(); writes != 1 || fx.api.Calls() != 1 {
		t.Fatal("revocation triggered another write or renewal")
	}
}

type persistedCodexFile struct {
	*codexlogintest.SandboxFile
	beforeWrite func() error
}

func (f *persistedCodexFile) WriteFileAtomic(ctx context.Context, path string, body []byte) error {
	if err := f.beforeWrite(); err != nil {
		return err
	}
	return f.SandboxFile.WriteFileAtomic(ctx, path, body)
}

func TestCodexLiveTurnUnregisteredRunsOnce(t *testing.T) {
	residents := sandboxops.NewCodexResidents(runtime.NewCodexLoginHub(nil))
	calls := 0
	_, _ = residents.ChatTurn(context.Background(), "7", func() (*gateway.ChatResult, error) {
		calls++
		return &gateway.ChatResult{Failed: true, ErrorText: "401 Unauthorized"}, nil
	})
	if calls != 1 {
		t.Fatalf("calls=%d", calls)
	}
}

func TestCodexLiveTurnRenewsAndRetriesOnce(t *testing.T) {
	fx := newCodexPluginFixture(t)
	copy0, version, err := fx.hub.Prepare(t.Context(), fx.id, "")
	if err != nil {
		t.Fatal(err)
	}
	file := codexlogintest.NewSandboxFile(copy0)
	fx.hub.Register(fx.id, "chat:7", file, "/root/.codex/auth.json", version)
	residents := sandboxops.NewCodexResidents(fx.hub)
	calls := 0
	refused := &gateway.ChatResult{Failed: true, ErrorText: "unexpected status 401 Unauthorized: Missing bearer, url: https://api.openai.com/v1/responses"}
	res, err := residents.ChatTurn(context.Background(), "7", func() (*gateway.ChatResult, error) {
		calls++
		if calls == 1 {
			return refused, nil
		}
		return &gateway.ChatResult{}, nil
	})
	if err != nil || res.Failed || calls != 2 || fx.api.Calls() != 1 {
		t.Fatalf("calls=%d refreshes=%d err=%v", calls, fx.api.Calls(), err)
	}
	body, _ := file.Contents()
	codexlogintest.AssertSandboxCopy(t, body, fx.storedAccess(t))

	// Still refused after the renewal: no second retry.
	calls = 0
	res, _ = residents.ChatTurn(context.Background(), "7", func() (*gateway.ChatResult, error) {
		calls++
		return refused, nil
	})
	if calls != 2 || !res.Failed || fx.api.Calls() != 2 {
		t.Fatalf("calls=%d refreshes=%d", calls, fx.api.Calls())
	}
	// A renewal that needs a new sign-in fails the turn without retrying.
	fx.api.Set(func(f *codexlogintest.TokenReply) {
		f.Status, f.Body = http.StatusUnauthorized, `{"error":"invalid_grant"}`
	})
	calls = 0
	_, _ = residents.ChatTurn(context.Background(), "7", func() (*gateway.ChatResult, error) {
		calls++
		return refused, nil
	})
	if calls != 1 {
		t.Fatalf("terminal renewal retried: calls=%d", calls)
	}
}

func TestCodexLiveTurnCancellationStopsAfterRefusal(t *testing.T) {
	fx := newCodexPluginFixture(t)
	copy0, version, err := fx.hub.Prepare(t.Context(), fx.id, "")
	if err != nil {
		t.Fatal(err)
	}
	fx.hub.Register(fx.id, "chat:7", codexlogintest.NewSandboxFile(copy0), "/root/.codex/auth.json", version)
	residents := sandboxops.NewCodexResidents(fx.hub)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	refused := &gateway.ChatResult{Failed: true, ErrorText: "unexpected status 401 Unauthorized: Missing bearer, url: https://api.openai.com/v1/responses"}
	calls := 0
	got, err := residents.ChatTurn(ctx, "7", func() (*gateway.ChatResult, error) {
		calls++
		cancel()
		return refused, nil
	})
	if got != refused || err != nil || calls != 1 || fx.api.Calls() != 0 {
		t.Fatalf("cancelled turn changed the first result: calls=%d renewals=%d", calls, fx.api.Calls())
	}
}
