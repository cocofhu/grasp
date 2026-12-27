package gateway

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

// TestLiveRunnerCreate exercises image defaults and authenticated services.
func TestLiveRunnerCreate(t *testing.T) {
	gw := liveGateway(t)
	apiKey := strings.TrimSpace(os.Getenv("GRASP_CURSOR_API_KEY"))
	if apiKey == "" {
		t.Fatal("GRASP_CURSOR_API_KEY required")
	}
	model := strings.TrimSpace(os.Getenv("GRASP_ACP_BRIDGE_MODEL"))
	if model == "" {
		model = "cursor-grok-4.5-high-fast"
	}

	name := "runner-live-" + time.Now().Format("150405")
	opts := liveOptions(t, name)
	opts.CreateTimeout = 20 * time.Minute
	m := NewManager(gw, opts)

	env := map[string]string{
		"SKIP_INNER_DOCKER": "1",
		"AGENT_PROVIDER":    "cursor",
		"ACP_BRIDGE_MODEL":  model,
		"CURSOR_API_KEY":    apiKey,
	}
	ApplyPasswords(env, "runner-live-token")

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	caps, err := gw.Capabilities(ctx)
	if err != nil || caps.DefaultImage == "" {
		t.Fatalf("capabilities: %+v %v", caps, err)
	}

	sb, err := m.Create(ctx, Spec{
		Name:      name,
		Env:       env,
		Resources: &GWResources{CPUCores: 2, MemoryMB: 4096, DiskGi: 25},
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	t.Cleanup(func() {
		sb.Destroy(context.Background())
	})

	got, err := gw.Get(ctx, sb.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Image != caps.DefaultImage {
		t.Fatalf("image = %q, want gateway default %q", got.Image, caps.DefaultImage)
	}
	if got.Endpoint("session") == "" || got.Endpoint("ssh") != "" || got.RuntimeBinding == "" {
		t.Fatalf("unexpected endpoints: %+v", got.Endpoints)
	}
	if got.Endpoint("cdp") == "" || got.Endpoint("novnc") == "" {
		t.Fatalf("missing cdp/novnc (preview stack): %+v", got.Endpoints)
	}

	if _, err := sb.Exec(ctx, 10*time.Second, "true"); err != nil {
		t.Fatalf("SSH stream: %v", err)
	}
	if err := WaitForACPReady(ctx, sb.Host, sb.Port, sb.Password, 3*time.Minute); err != nil {
		t.Fatalf("ACP ready: %v", err)
	}
	// Env may live on the entrypoint child, not PID 1; assert via login cookie path
	// (already covered by WaitForACPReady) and gateway image/endpoints above.
	t.Logf("ok id=%s image=%s session=%s novnc=%s cdp=%s", sb.ID, got.Image, got.Endpoint("session"), got.Endpoint("novnc"), got.Endpoint("cdp"))
}
