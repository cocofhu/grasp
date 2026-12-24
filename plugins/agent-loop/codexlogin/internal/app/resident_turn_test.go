package app

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/cocofhu/grasp/plugins/agent-loop/codexlogin/codexlogintest"
	"github.com/cocofhu/grasp/plugins/agent/credentials/credentialtest"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	sandboxops "github.com/cocofhu/grasp/plugins/sandbox/manager"
	"github.com/cocofhu/grasp/plugins/sandbox/runtime"
)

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
	fx := newCodexMgrFixture(t, credentialtest.CodexAccess(0, time.Now().Add(240*time.Hour)))
	copy0, version, err := fx.m.EnsureFresh(context.Background(), fx.id)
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
	codexlogintest.AssertSandboxCopy(t, body, fx.stored(t).AccessToken())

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
	fx := newCodexMgrFixture(t, credentialtest.CodexAccess(0, time.Now().Add(240*time.Hour)))
	copy0, version, err := fx.m.EnsureFresh(context.Background(), fx.id)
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
		t.Fatalf("cancelled turn changed the first result: calls=%d renewals=%d result=%+v err=%v", calls, fx.api.Calls(), got, err)
	}
}
