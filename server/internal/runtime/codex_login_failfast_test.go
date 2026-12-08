package runtime

import (
	"context"
	"errors"
	"io"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/cocofhu/grasp/internal/codexoauth"

	"github.com/cocofhu/grasp/internal/clicatalog"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/prompts"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
)

const codex401 = "failed to connect to websocket: HTTP error: 401 Unauthorized, url: wss://api.openai.com/v1/responses"

func (b *fakeBridge) turnCount() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.turns
}

func TestRunAgentCodexLoginRejectedFailsFast(t *testing.T) {
	p, mgr, req := codexSetup(t, func(int) turnAction { return turnAction{errorText: codex401, failed: true} })
	_, err := p.RunAgent(context.Background(), req)
	if !errors.Is(err, ErrCodexLoginRejected) {
		t.Fatalf("err = %v, want ErrCodexLoginRejected", err)
	}
	if isRetryableSandboxErr(err) {
		t.Fatalf("login rejection must not be retryable: %v", err)
	}
	if mgr.createCount() != 1 {
		t.Fatalf("create count = %d, want 1 (no sandbox retry)", mgr.createCount())
	}
	if n := mgr.bridge(0).turnCount(); n != 1 {
		t.Fatalf("turns = %d, want 1 (no re-prompt after a refused login)", n)
	}
}

func codexSetup(t *testing.T, turn func(int) turnAction) (*acpProvider, *fakeManager, NodeReq) {
	t.Helper()
	p, _, _, mgr, _, req := setupProviderBackend(t, clicatalog.BackendCodex, func(int) chatFunc { return turn })
	p.opts.ModelBinding = testModelBinding
	return p, mgr, req
}

func TestRunAgentCodexLoginRejectedOnNudgeTurn(t *testing.T) {
	p, mgr, req := codexSetup(t, func(turn int) turnAction {
		if turn == 0 {
			return turnAction{narration: "working"}
		}
		return turnAction{errorText: codex401, failed: true}
	})
	_, err := p.RunAgent(context.Background(), req)
	if !errors.Is(err, ErrCodexLoginRejected) {
		t.Fatalf("err = %v, want ErrCodexLoginRejected", err)
	}
	if !strings.Contains(err.Error(), "401 Unauthorized") {
		t.Fatalf("CLI detail dropped: %q", err.Error())
	}
	if n := mgr.bridge(0).turnCount(); n != 2 {
		t.Fatalf("turns = %d, want 2 (first turn + one failed re-prompt)", n)
	}
}

func TestRunAgentCodex401InNarrationIsNotLoginFailure(t *testing.T) {
	p, _, req := codexSetup(t, func(int) turnAction {
		return turnAction{narration: "curl said: " + codex401, produces: map[string]string{"report.md": "ok"}, outcome: true}
	})
	if _, err := p.RunAgent(context.Background(), req); err != nil {
		t.Fatalf("successful turn mentioning 401 must not fail: %v", err)
	}
}

func TestCodexLoginRejectionIsRecognizedInEveryLanguage(t *testing.T) {
	for _, text := range []string{
		prompts.Message(lang.ZH, ErrCodexLoginRejected),
		prompts.Message(lang.EN, ErrCodexLoginRejected),
		"gateway: " + codexoauth.LegacyGatewayRepaste,
		"gateway: " + codexoauth.LegacyRepasteMark,
		// The English sandbox runtime writes the English catalog entry verbatim
		// (sandbox-gateway/sandbox/internal/i18n CodexLoginRepaste).
		"agent chat: The Codex login expired or cannot be refreshed. Sign in to ChatGPT again with a device code in the workspace credentials, or re-paste the login file (~/.codex/auth.json).",
		prompts.Message(lang.EN, CodexLoginRejected(errors.New("agent chat: 401"))),
	} {
		if !IsCodexAuthRejectionText(text) {
			t.Errorf("%q must classify as a login rejection", text)
		}
	}
	if !strings.Contains(codexoauth.LegacyGatewayRepaste, codexoauth.LegacyRepasteMark) {
		t.Fatal("the gateway text must carry the mark older records share")
	}
}

func TestRunAgentFailedTurnOnOtherBackendKeepsNudging(t *testing.T) {
	p, _, _, mgr, _, req := setupProvider(t, func(int) chatFunc {
		return func(int) turnAction { return turnAction{errorText: codex401, failed: true} }
	})
	_, err := p.RunAgent(context.Background(), req)
	if errors.Is(err, ErrCodexLoginRejected) {
		t.Fatalf("non-Codex backend must not report a Codex login failure: %v", err)
	}
	if n := mgr.bridge(0).turnCount(); n < 2 {
		t.Fatalf("turns = %d, want re-prompts to continue", n)
	}
}

func TestAsCodexLoginErr(t *testing.T) {
	if got := asCodexLoginErr(nil); got != ErrCodexLoginRejected {
		t.Fatalf("nil -> %v", got)
	}
	base := errors.New("agent chat: boom")
	wrapped := asCodexLoginErr(base)
	if !errors.Is(wrapped, ErrCodexLoginRejected) || !errors.Is(wrapped, base) {
		t.Fatalf("wrapped must match both: %v", wrapped)
	}
	if got := prompts.Message(lang.EN, wrapped); got != prompts.Message(lang.EN, ErrCodexLoginRejected)+": agent chat: boom" {
		t.Fatalf("message = %q", got)
	}
	carried := errors.New("agent chat: " + codexoauth.LegacyGatewayRepaste)
	got := asCodexLoginErr(carried)
	if !errors.Is(got, ErrCodexLoginRejected) || got.Error() != carried.Error() {
		t.Fatalf("carried message must not repeat: %q", got.Error())
	}
	if prompts.Message(lang.EN, got) != prompts.Message(lang.EN, ErrCodexLoginRejected) {
		t.Fatalf("carried message must render in the reader's language: %q", prompts.Message(lang.EN, got))
	}
	if asCodexLoginErr(wrapped) != wrapped {
		t.Fatal("already wrapped error must be returned as is")
	}
}

func TestSettleCodexLoginWrapsRejectedError(t *testing.T) {
	p := &acpProvider{backend: clicatalog.BackendCodex}
	req := NodeReq{RunID: "r", NodeID: "n"}
	err := p.settleCodexLogin(req, errors.New("agent chat: "+codex401), nil)
	if !errors.Is(err, ErrCodexLoginRejected) {
		t.Fatalf("err = %v, want ErrCodexLoginRejected", err)
	}
	if err := p.settleCodexLogin(req, nil, nil); err != nil {
		t.Fatalf("no error and no rejection must stay nil: %v", err)
	}
}

// codexHubSetup wires a hub whose source renews the login once per stale token
// and records every auth.json write the hub sends to the sandbox.
func codexHubSetup(t *testing.T, turn func(int) turnAction) (*acpProvider, *fakeManager, NodeReq, *fakeCodexSource, *atomic.Int32) {
	t.Helper()
	var writes atomic.Int32
	restore := sandbox.SetExecHook(func(_ context.Context, _ string, _ int, command string, stdin io.Reader) ([]byte, error) {
		if strings.Contains(execHookBody(command, stdin), "base64 -d") {
			writes.Add(1)
		}
		return nil, nil
	})
	t.Cleanup(restore)
	p, mgr, req := codexSetup(t, turn)
	src := &fakeCodexSource{}
	hub := NewCodexLoginHub(src)
	src.hub = hub
	p.opts.CodexLogins = hub
	return p, mgr, req, src, &writes
}

func TestRunAgentCodexLoginRenewedAndRetriedOnce(t *testing.T) {
	p, mgr, req, src, writes := codexHubSetup(t, func(turn int) turnAction {
		if turn == 0 {
			return turnAction{errorText: codex401, failed: true}
		}
		return turnAction{narration: "done", produces: map[string]string{"report.md": "ok"}, outcome: true}
	})
	if _, err := p.RunAgent(context.Background(), req); err != nil {
		t.Fatalf("turn must succeed after the platform renews the login: %v", err)
	}
	if src.refreshes != 1 || src.ensures != 1 {
		t.Fatalf("refreshes=%d ensures=%d", src.refreshes, src.ensures)
	}
	if n := mgr.bridge(0).turnCount(); n < 2 {
		t.Fatalf("turns = %d, want the refused turn plus a retry", n)
	}
	if writes.Load() != 1 {
		t.Fatalf("auth.json writes = %d, want 1", writes.Load())
	}
	if p.opts.CodexLogins.Registered(p.codexHubKey(req)) {
		t.Fatal("finished node must unregister")
	}
}

func TestRunAgentCodexLoginRetryStillRefusedFailsFast(t *testing.T) {
	p, mgr, req, src, _ := codexHubSetup(t, func(int) turnAction { return turnAction{errorText: codex401, failed: true} })
	_, err := p.RunAgent(context.Background(), req)
	if !errors.Is(err, ErrCodexLoginRejected) {
		t.Fatalf("err = %v", err)
	}
	if n := mgr.bridge(0).turnCount(); n != 2 || src.refreshes != 1 {
		t.Fatalf("turns=%d refreshes=%d, want one retry and one refresh", n, src.refreshes)
	}
}

func TestRunAgentCodexLoginTerminalRefreshFailsFast(t *testing.T) {
	p, mgr, req, src, _ := codexHubSetup(t, func(int) turnAction { return turnAction{errorText: codex401, failed: true} })
	src.mu.Lock()
	src.gen = 0
	src.mu.Unlock()
	p.opts.CodexLogins.SetSource(&terminalSource{fakeCodexSource: src})
	_, err := p.RunAgent(context.Background(), req)
	if !errors.Is(err, ErrCodexLoginRejected) {
		t.Fatalf("err = %v", err)
	}
	if n := mgr.bridge(0).turnCount(); n != 1 {
		t.Fatalf("turns = %d, a terminal renewal failure must not retry", n)
	}
}

type terminalSource struct{ *fakeCodexSource }

func (s *terminalSource) ForceRefresh(context.Context, string, string) (string, string, error) {
	return "", "", ErrCodexLoginRejected
}
