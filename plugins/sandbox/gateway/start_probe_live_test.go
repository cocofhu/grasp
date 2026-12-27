package gateway

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLiveStartWithPasswordsAndInject(t *testing.T) {
	gw := liveGateway(t)
	name := NewContainerName()
	opts := liveOptions(t, name)
	home := t.TempDir()
	_ = os.MkdirAll(filepath.Join(home, "rules"), 0755)
	_ = os.WriteFile(filepath.Join(home, "mcp.json"), []byte(`{"mcpServers":{}}`), 0644)
	_ = os.WriteFile(filepath.Join(home, "rules", "base.md"), []byte("x"), 0644)

	m := NewManager(gw, opts)
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Minute)
	defer cancel()

	env := map[string]string{"SKIP_INNER_DOCKER": "1"}
	ApplyPasswords(env, "probe-token-xyz")
	t0 := time.Now()
	sb, err := m.Create(ctx, Spec{
		Name: name, ConfigHome: home, ConfigRoot: "/root/.cursor", Env: env,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	t.Cleanup(func() { _ = m.DestroyByName(context.Background(), sb.ID) })
	t.Logf("create_ok id=%s elapsed=%s session=%s:%d", sb.ID, time.Since(t0), sb.Host, sb.Port)

	if sb.Password != "probe-token-xyz" {
		t.Fatalf("sb.Password not propagated: %q", sb.Password)
	}
	// Unified auth (WS layer): the bridge must reject an unauthenticated /ws
	// dial and accept one carrying the login cookie. This is exactly what the
	// platform's ACP client + WaitForACPReady rely on. (The in-container
	// Cursor agent's own session/new login needs a real CURSOR_API_KEY, which a
	// bare probe sandbox lacks, so we assert the bridge auth, not agent auth.)
	if err := WaitForACPReady(ctx, sb.Host, sb.Port, "", 15*time.Second); err == nil {
		t.Fatal("bridge accepted unauthenticated /ws dial; expected auth to be enforced")
	}
	t.Log("unauthenticated /ws dial rejected (auth enforced)")
	if err := WaitForACPReady(ctx, sb.Host, sb.Port, sb.Password, 2*time.Minute); err != nil {
		t.Fatalf("WaitForACPReady (authed): %v", err)
	}
	t.Log("authenticated /ws dial accepted (acp ready)")

	envCmd, err := newSafeCmd("cat", "/proc/1/environ")
	if err != nil {
		t.Fatal(err)
	}
	out, err := sb.creds().run(ctx, 20*time.Second, envCmd)
	if err != nil {
		t.Fatalf("environ: %v", err)
	}
	envOut := strings.ReplaceAll(string(out), "\x00", "\n")
	for _, k := range []string{"ROOT_PASSWORD=probe-token-xyz", "ACP_BRIDGE_PASSWORD=probe-token-xyz"} {
		if !strings.Contains(envOut, k) {
			t.Fatal("missing startup password")
		}
	}
	if strings.Contains(envOut, "GRASP_RUNTIME_URL=") || strings.Contains(envOut, "SANDBOX_INJECT_HEADERS=") {
		t.Fatal("bootstrap inputs leaked into Runtime")
	}
	testCmd, err := newSafeCmd("test", "-f", "/root/.cursor/mcp.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sb.creds().run(ctx, 20*time.Second, testCmd); err != nil {
		t.Fatalf("mcp.json missing after inject: %v", err)
	}
}
