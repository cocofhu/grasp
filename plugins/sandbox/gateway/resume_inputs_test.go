package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	hostingapi "github.com/cocofhu/grasp/plugins/code-hosting/api"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

func TestResumeRechecksOwnerAfterPreparingInputs(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Error("stale writer issued a gateway mutation")
		}
		_ = json.NewEncoder(w).Encode(GWSandbox{ID: "saved", Status: "stopped", WorkspaceDir: "/root/workspace", EnvKeys: []string{"SANDBOX_INJECT"}})
	}))
	defer srv.Close()
	runtimePath := filepath.Join(t.TempDir(), "runtime.tgz")
	writeRuntime(t, runtimePath, testVersion('b'), 2)
	store := testBundles(t, localID("saved"))
	mgr := NewManager(fixtureRunnerClient(srv.URL, ""), ManagerOptions{InstallationID: testInstallationID, InjectStore: store, InjectAdvertise: func() string { return "http://control" }, Runtime: NewRuntimeBundle(runtimePath)})
	lost := errors.New("lease lost")
	check := func(context.Context) error {
		var row sandboxschema.Sandbox
		if err := store.db.First(&row).Error; err != nil || len(row.WorkspaceLeases.Bundles) != 1 {
			t.Fatalf("expected one published grant before checking the writer: %v", err)
		}
		return lost
	}
	if _, err := mgr.ResumePreparedChecked(t.Context(), localID("saved"), Spec{}.ForProject(), check); !errors.Is(err, lost) {
		t.Fatalf("prepared: %v", err)
	}
	store.assertNoGrants(t)
	if _, err := mgr.ResumeChecked(t.Context(), localID("saved"), check); !errors.Is(err, lost) {
		t.Fatalf("resume: %v", err)
	}
	store.assertNoGrants(t)
}

func coldResumeSpec(t *testing.T) Spec {
	t.Helper()
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, "mcp.json"), []byte(`{"mcpServers":{"current":{"url":"http://current/mcp"}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	return Spec{
		ConfigHome: home, ConfigRoot: "/root/.codex", WorkspaceDir: "/new/profile/workspace",
		Env:            map[string]string{"AGENT_PROVIDER": "codex", "CONFIG_ROOT": "/root/.codex", "WORKSPACE_DIR": "/new/profile/workspace"},
		GitCredentials: []hostingapi.GitCredential{{ID: "selected", Kind: hostingapi.CredentialGitHubHTTPS, Secret: "fresh-private-token"}},
	}
}

func TestColdResumeRebuildsConfigurationGitAndRuntimeInputs(t *testing.T) {
	store := testBundles(t, localID("retained"))
	runtimePath := filepath.Join(t.TempDir(), "runtime.tgz")
	runtimeData := writeRuntime(t, runtimePath, testVersion('b'), 2)
	started := 0
	var published []string
	var token string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			var opts GWStartOptions
			if err := json.NewDecoder(r.Body).Decode(&opts); err != nil {
				t.Error(err)
			}
			started++
			if opts.RestoreEnv["AGENT_PROVIDER"] != "codex" || opts.RestoreEnv["CONFIG_ROOT"] != "/root/.codex" || opts.RestoreEnv["SANDBOX_INJECT"] == "" {
				t.Error("cold start lost the current tool or configuration")
			}
			if !slices.Contains(opts.ReplaceEnvKeys, "OLD_CUSTOM_KEY") || !slices.Contains(opts.ReplaceEnvKeys, "CURSOR_API_KEY") || slices.Contains(opts.ReplaceEnvKeys, "SSH_KEY") || slices.Contains(opts.ReplaceEnvKeys, "WORKSPACE_DIR") {
				t.Errorf("replacement names: %v", opts.ReplaceEnvKeys)
			}
			if _, ok := opts.RestoreEnv["WORKSPACE_DIR"]; ok {
				t.Error("cold start attempted to move the workspace")
			}
			token = strings.TrimPrefix(opts.RuntimeHeaders, "Authorization: Bearer ")
			published = append(published, checkResumeBundles(t, store, opts, runtimeData)...)
			w.WriteHeader(200)
			return
		}
		_ = json.NewEncoder(w).Encode(GWSandbox{ID: "retained", Status: "running", WorkspaceDir: "/original/workspace", EnvKeys: []string{"OLD_CUSTOM_KEY", "CURSOR_API_KEY", "SANDBOX_INJECT", "SSH_KEY", "WORKSPACE_DIR"}, Endpoints: map[string]string{"session": "127.0.0.1:8765"}})
	}))
	defer server.Close()
	mgr := NewManager(fixtureRunnerClient(server.URL, ""), ManagerOptions{InstallationID: testInstallationID, WorkspaceDir: "/different/default", InjectStore: store, InjectAdvertise: func() string { return "http://control" }, Runtime: NewRuntimeBundle(runtimePath), CreateTimeout: time.Second})
	sb, err := mgr.ResumePrepared(context.Background(), localID("retained"), coldResumeSpec(t))
	if err != nil || started != 1 || sb.WorkspaceDir != "/original/workspace" || sb.ConfigRoot != "/root/.codex" {
		t.Fatalf("restored=%+v starts=%d err=%v", sb, started, err)
	}
	for _, id := range published {
		if _, err := store.Read(t.Context(), id, token); err != nil {
			t.Error("cold-start bundle expired before asynchronous bootstrap could fetch it")
		}
	}
}

func checkResumeBundles(t *testing.T, store *bundleFixture, opts GWStartOptions, runtimeData []byte) []string {
	t.Helper()
	if opts.RestoreEnv["SANDBOX_INJECT_HEADERS"] != opts.RuntimeHeaders {
		t.Error("cold-start runtime and injected bundles have different download headers")
	}
	var published []string
	token := strings.TrimPrefix(opts.RuntimeHeaders, "Authorization: Bearer ")
	for part := range strings.SplitSeq(opts.RestoreEnv["SANDBOX_INJECT"], ",") {
		pair := strings.SplitN(part, "|", 2)
		id := bundleIDFromURL(pair[0])
		published = append(published, id)
		data, err := store.Read(t.Context(), id, token)
		if err != nil {
			t.Error("configuration bundle is not downloadable at start")
			continue
		}
		files := untarRuntime(t, data)
		if pair[1] == "/root/.codex" {
			if !strings.Contains(files["mcp.json"], "http://current/mcp") {
				t.Error("MCP configuration is missing")
			}
		} else if pair[1] == SSHInjectStagingDir {
			content, _ := json.Marshal(files)
			if !strings.Contains(string(content), "fresh-private-token") {
				t.Error("selected private Git credential is missing")
			}
		}
	}
	id := bundleIDFromURL(opts.RuntimeURL)
	published = append(published, id)
	if data, err := store.Read(t.Context(), id, token); err != nil || string(data) != string(runtimeData) {
		t.Error("fresh runtime URL is missing")
	}
	if opts.RestoreEnv["GRASP_RUNTIME_URL"] != opts.RuntimeURL {
		t.Error("runtime bootstrap and injected runtime diverge")
	}
	return published
}

func TestColdResumeMissingInputsNeverStartsOrDiscardsSavedGuest(t *testing.T) {
	starts, deletes := 0, 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			starts++
		}
		if r.Method == http.MethodDelete {
			deletes++
		}
		_ = json.NewEncoder(w).Encode(GWSandbox{ID: "saved"})
	}))
	defer server.Close()
	mgr := NewManager(fixtureRunnerClient(server.URL, ""), ManagerOptions{InstallationID: testInstallationID, InjectStore: testBundles(t, localID("saved")), InjectAdvertise: func() string { return "http://control" }})
	for _, home := range []string{"", filepath.Join(t.TempDir(), "missing")} {
		if _, err := mgr.ResumePrepared(context.Background(), localID("saved"), Spec{ConfigHome: home}); err == nil {
			t.Fatal("missing configuration was accepted")
		}
	}
	if starts != 0 || deletes != 0 {
		t.Fatalf("starts=%d deletes=%d", starts, deletes)
	}
}

func TestColdResumeRejectsMissingWorkspaceBeforeStart(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		_ = json.NewEncoder(w).Encode(GWSandbox{ID: "retained", EnvKeys: []string{"WORKSPACE_DIR"}})
	}))
	defer server.Close()
	mgr := NewManager(fixtureRunnerClient(server.URL, ""), ManagerOptions{InstallationID: testInstallationID, WorkspaceDir: "/different"})
	_, err := mgr.ResumePrepared(t.Context(), localID("retained"), Spec{ConfigHome: t.TempDir(), WorkspaceDir: "/new"})
	if err == nil || !strings.Contains(err.Error(), "saved workspace directory") {
		t.Fatalf("missing saved path accepted or detected too late: %v", err)
	}
}
