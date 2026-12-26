package gateway

import (
	"archive/tar"
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPackConfigHomeTar(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "rules"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "mcp.json"), []byte(`{"mcpServers":{}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "rules", "base.md"), []byte("# base"), 0o644); err != nil {
		t.Fatal(err)
	}

	var payload bytes.Buffer
	if err := writeConfigHomeTar(&payload, dir); err != nil {
		t.Fatalf("pack: %v", err)
	}
	names := tarNames(t, payload.Bytes())
	if !names["mcp.json"] || !names["rules/base.md"] {
		t.Fatalf("tar missing entries: %v", names)
	}
}

func tarNames(t *testing.T, payload []byte) map[string]bool {
	t.Helper()
	tr := tar.NewReader(bytes.NewReader(payload))
	out := map[string]bool{}
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("tar read: %v", err)
		}
		out[strings.TrimSuffix(hdr.Name, "/")] = true
	}
	return out
}

func TestManagerUsesOnlyTheBootstrapBatchForConfiguration(t *testing.T) {
	gw, _ := newInlineGW(t)
	m := NewManager(gw, ManagerOptions{
		InstallationID: testInstallationID,
		WorkspaceDir:   "/root/workspace",
		InjectStore:    testBundles(t, "grasp-sb-cfg"),
	})

	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, "rules"), 0o755); err != nil {
		t.Fatal(err)
	}
	wantMCP := `{"mcpServers":{"grasp-tool":{"url":"http://api.example.com/mcp/sessions/r1"}}}`
	if err := os.WriteFile(filepath.Join(home, "mcp.json"), []byte(wantMCP), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "rules", "base.md"), []byte("rule"), 0o644); err != nil {
		t.Fatal(err)
	}

	m.executor = func(_ context.Context, _ string, _ int, command string, _ io.Reader) ([]byte, error) {
		if strings.Contains(command, ".cursor") || strings.Contains(command, "mcp.json") {
			t.Fatal("unexpected SSH configuration repair")
		}
		return nil, nil
	}

	sb, err := m.Create(context.Background(), Spec{
		Name:       "grasp-sb-cfg",
		ConfigHome: home,
		ConfigRoot: "/root/.cursor",
		Env:        map[string]string{BridgePasswordEnv: testBridgePassword},
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if sb.ConfigRoot != "/root/.cursor" {
		t.Errorf("ConfigRoot = %q", sb.ConfigRoot)
	}
}
