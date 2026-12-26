package gateway

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/link"
	hostingapi "github.com/cocofhu/grasp/plugins/code-hosting/api"
)

func TestPackConfigHomeTarGz(t *testing.T) {
	dir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(dir, "rules"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "mcp.json"), []byte(`{"mcpServers":{}}`), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "rules", "base.md"), []byte("# base"), 0o644)

	gz, err := PackConfigHomeTarGz(dir)
	if err != nil {
		t.Fatal(err)
	}
	gr, err := gzip.NewReader(bytes.NewReader(gz))
	if err != nil {
		t.Fatal(err)
	}
	defer gr.Close()
	names := map[string]bool{}
	tr := tar.NewReader(gr)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		names[strings.TrimSuffix(hdr.Name, "/")] = true
	}
	if !names["mcp.json"] || !names["rules/base.md"] {
		t.Fatalf("names=%v", names)
	}
}

func TestBundleStoreAuth(t *testing.T) {
	s := testBundles(t, "fixture")
	set := s.publish(t, DefaultInjectBundleTTL, []byte("hello-tgz"))
	id, token := set.Refs[0], set.Token
	if id == "" || token == "" {
		t.Fatal("empty id/token")
	}
	if _, err := s.Read(t.Context(), id, "wrong"); err == nil {
		t.Fatal("wrong token accepted")
	}
	data, err := s.Read(t.Context(), id, token)
	if err != nil || string(data) != "hello-tgz" {
		t.Fatalf("get = %q err=%v", data, err)
	}

	srv := httptest.NewServer(BundleHandler{Store: s})
	t.Cleanup(srv.Close)

	req, _ := http.NewRequest(http.MethodGet, srv.URL+link.BootReadPath+id, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("status=%d", resp.StatusCode)
	}
	body, _ := io.ReadAll(resp.Body)
	if string(body) != "hello-tgz" {
		t.Fatalf("body=%q", body)
	}
}

func createBatch(t *testing.T, req map[string]any, roles ...string) link.Bootstrap {
	t.Helper()
	var b link.Bootstrap
	raw, err := json.Marshal(req["bootstrap"])
	if err != nil || json.Unmarshal(raw, &b) != nil || b.Grant == "" || b.Token == "" || len(b.Files) != len(roles) {
		t.Fatal("incomplete batch")
	}
	for i, role := range roles {
		f := b.Files[i]
		if f.Role != role || len(f.Digest) != 64 || f.Size <= 0 || (role == link.BootConfig && f.Destination != "/root/.cursor") {
			t.Fatalf("wrong batch file %d", i)
		}
	}
	env, _ := json.Marshal(req["env"])
	if strings.Contains(string(env), b.Token) || strings.Contains(string(env), "GRASP_RUNTIME_URL") || strings.Contains(string(env), "SANDBOX_INJECT") {
		t.Fatal("leaked bootstrap into guest environment")
	}
	return b
}

func TestManagerCreateUsesBootstrapBatch(t *testing.T) {

	gw, fg := newInlineGW(t)
	store := testBundles(t, "grasp-sb-inj")
	m := NewManager(gw, ManagerOptions{
		InstallationID: testInstallationID,
		WorkspaceDir:   "/root/workspace",
		SyncConfigHome: false, // no SSH; inject only
		InjectStore:    store,
	})

	home := t.TempDir()
	_ = os.MkdirAll(filepath.Join(home, "rules"), 0o755)
	_ = os.WriteFile(filepath.Join(home, "mcp.json"), []byte(`{"mcpServers":{"a":{"url":"http://x"}}}`), 0o644)
	_ = os.WriteFile(filepath.Join(home, "rules", "base.md"), []byte("rule"), 0o644)

	sb, err := m.Create(context.Background(), Spec{
		Name:       "grasp-sb-inj",
		ConfigHome: home,
		ConfigRoot: "/root/.cursor",
		Env: map[string]string{
			"GITHUB_TOKEN":    "gh-tok",
			"GITLAB_TOKEN":    "gl-tok",
			BridgePasswordEnv: testBridgePassword,
		},
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if sb.ConfigRoot != "/root/.cursor" {
		t.Errorf("ConfigRoot=%q", sb.ConfigRoot)
	}
	env, _ := fg.lastCreate["env"].(map[string]any)
	if env == nil {
		t.Fatalf("create missing env: %+v", fg.lastCreate)
	}
	createBatch(t, fg.lastCreate, link.BootGit, link.BootConfig)
	if _, ok := env["GITHUB_TOKEN"]; ok {
		t.Fatalf("env Git tokens must not reach the sandbox: %+v", env)
	}
	if _, ok := env["GITLAB_TOKEN"]; ok {
		t.Fatalf("env Git tokens must not reach the sandbox: %+v", env)
	}
	if _, ok := env["GIT_SSH_PRIVATE_KEY"]; ok {
		t.Fatal("GIT_SSH_PRIVATE_KEY must not appear in create env")
	}
	if _, ok := env["GIT_SSH_KNOWN_HOSTS"]; ok {
		t.Fatal("GIT_SSH_KNOWN_HOSTS must not appear in create env")
	}
	// No second configuration channel is needed.
	if cfg, _ := fg.lastCreate["config"].(map[string]any); cfg != nil {
		t.Fatalf("expected no gateway config inject with a bootstrap batch, got %+v", cfg)
	}
}

func TestManagerCreateGitCatalogAndConfigMultiInject(t *testing.T) {

	gw, fg := newInlineGW(t)
	store := testBundles(t, "grasp-sb-ssh")
	m := NewManager(gw, ManagerOptions{
		InstallationID: testInstallationID,
		WorkspaceDir:   "/root/workspace",
		SyncConfigHome: false,
		InjectStore:    store,
	})

	home := t.TempDir()
	_ = os.WriteFile(filepath.Join(home, "mcp.json"), []byte(`{}`), 0o644)

	spec := Spec{
		Name:       "grasp-sb-ssh",
		ConfigHome: home,
		ConfigRoot: "/root/.cursor",
		Env: map[string]string{
			"GITHUB_TOKEN":    "gh",
			"GITLAB_TOKEN":    "gl",
			BridgePasswordEnv: testBridgePassword,
		},
		GitCredentials: []hostingapi.GitCredential{{ID: "gh", Kind: hostingapi.CredentialGitHubHTTPS, Secret: "catalog-token"}},
	}

	if _, err := m.Create(context.Background(), spec); err != nil {
		t.Fatalf("Create: %v", err)
	}
	env, _ := fg.lastCreate["env"].(map[string]any)
	createBatch(t, fg.lastCreate, link.BootGit, link.BootConfig)
	if _, ok := env["GITHUB_TOKEN"]; ok {
		t.Fatalf("env Git tokens must not reach the sandbox: %+v", env)
	}
	if _, ok := env["GITLAB_TOKEN"]; ok {
		t.Fatalf("env Git tokens must not reach the sandbox: %+v", env)
	}
}
