package projectchat

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestSessionEnvironmentAndOverlay(t *testing.T) {
	parent := t.TempDir()
	t.Setenv("HOME", parent)
	t.Setenv("GRASP_MODEL_API_KEY", "unrelated")
	t.Setenv("GRASP_DISABLE_NATIVE_COMPACTION", "codex,opencode")
	t.Setenv("SIBLING_SECRET", "do-not-inherit")
	home := filepath.Join(parent, ".grasp/chats/session")
	spec := launchConfig{CWD: t.TempDir(), Env: map[string]string{
		"AGENT_PROVIDER": "codex", "GRASP_MODEL_API_KEY": "key", "CONFIG_ROOT": "/root/.codex", "HOME": "/root", "ACP_BRIDGE_PASSWORD": "secret",
		"GRASP_PROJECT_RUNTIME": "1", "GRASP_DISABLE_NATIVE_COMPACTION": "",
	}, Files: []configFile{{Name: "skills/run.sh", Data: []byte("run"), Exec: true}, {Name: "auth.json", Data: []byte("before")}}}
	root, err := spec.configRoot()
	if err != nil || root != ".codex" {
		t.Fatalf("root=%s err=%v", root, err)
	}
	if err := spec.install(home, root); err != nil {
		t.Fatal(err)
	}
	values := map[string]string{}
	for _, entry := range spec.environment("session", home, root) {
		k, v, _ := strings.Cut(entry, "=")
		values[k] = v
	}
	for k, want := range map[string]string{
		"HOME": home, "WORKSPACE_DIR": spec.CWD, "GRASP_CHAT_WORKER": "session", "CODEX_HOME": filepath.Join(home, root), "GIT_CONFIG_GLOBAL": filepath.Join(parent, ".gitconfig"),
		"GRASP_DISABLE_NATIVE_COMPACTION": "codex,opencode", "SIBLING_SECRET": "", "GRASP_MODEL_API_KEY": "key", "ACP_BRIDGE_PASSWORD": "", "GRASP_PROJECT_RUNTIME": "", "TMPDIR": filepath.Join(home, ".tmp"),
	} {
		if values[k] != want {
			t.Errorf("unexpected value for %s", k)
		}
	}
	base := filepath.Join(home, root)
	old := filepath.Join(base, "skills/run.sh")
	if stat, err := os.Stat(old); err != nil || stat.Mode().Perm() != 0700 {
		t.Fatal("executable mode lost")
	}
	session := filepath.Join(base, "native-history.log")
	if err := os.WriteFile(session, []byte("history"), 0600); err != nil {
		t.Fatal(err)
	}
	spec.Files = []configFile{{Name: "auth.json", Data: []byte("after")}}
	if err := spec.install(home, root); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatalf("obsolete grant still present: %v", err)
	}
	for path, want := range map[string]string{session: "history", filepath.Join(base, "auth.json"): "after"} {
		if data, err := os.ReadFile(path); err != nil || string(data) != want {
			t.Errorf("wrong data for %s", path)
		}
	}
}

func TestRejectUnscopedLaunch(t *testing.T) {
	workspace, other := t.TempDir(), t.TempDir()
	escape := filepath.Join(workspace, "escape")
	if err := os.Symlink(other, escape); err != nil {
		t.Fatal(err)
	}
	for _, cwd := range []string{other, escape, workspace + "/escape/..", ".", workspace + "/missing"} {
		if _, err := (launchConfig{CWD: cwd}).openDirectory(workspace); !errors.Is(err, errConfig) {
			t.Fatalf("accepted cwd %q", cwd)
		}
	}
	for _, tc := range []struct{ agent, root, file string }{
		{"unknown", "", "auth.json"}, {"", "", "auth.json"},
		{"codex", "../other", "x"}, {"codex", ".grasp", "x"}, {"codex", ".codex", "../../outside"},
	} {
		spec := launchConfig{Env: map[string]string{"AGENT_PROVIDER": tc.agent, "CONFIG_ROOT": tc.root}, Files: []configFile{{Name: tc.file}}}
		if _, err := spec.configRoot(); !errors.Is(err, errConfig) {
			t.Fatalf("accepted %+v", tc)
		}
	}
	if err := (launchConfig{}).install(escape, ".codex"); !errors.Is(err, errConfig) {
		t.Fatalf("accepted redirected home: %v", err)
	}
}

func TestProjectSourceMount(t *testing.T) {
	workspace := t.TempDir()
	source := filepath.Join(filepath.Dir(workspace), "source")
	if err := os.MkdirAll(filepath.Join(source, "web"), 0700); err != nil {
		t.Fatal(err)
	}
	dir, err := (launchConfig{CWD: source}).openDirectory(workspace)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = dir.Close() }()
	for _, other := range []string{filepath.Join(source, "web"), filepath.Dir(workspace), t.TempDir()} {
		if _, err := (launchConfig{CWD: other}).openDirectory(workspace); !errors.Is(err, errConfig) {
			t.Fatal("accepted an unrelated directory", other, err)
		}
	}
	if err := os.Rename(source, source+"-old"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(t.TempDir(), source); err != nil {
		t.Fatal(err)
	}
	if _, err := (launchConfig{CWD: source}).openDirectory(workspace); !errors.Is(err, errConfig) {
		t.Fatal("accepted redirected source", err)
	}
}

func TestCheckoutLinkSwapCannotRedirectWorker(t *testing.T) {
	workspace := t.TempDir()
	checkout := filepath.Join(workspace, "repo")
	if err := os.Mkdir(checkout, 0700); err != nil {
		t.Fatal(err)
	}
	dir, err := (launchConfig{CWD: checkout}).openDirectory(workspace)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = dir.Close() }()
	pinned := checkout + "-original"
	if err := os.Rename(checkout, pinned); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(t.TempDir(), checkout); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), "/bin/pwd", "-P")
	cmd.Dir = fmt.Sprintf("/proc/self/fd/%d", dir.Fd())
	if out, err := cmd.Output(); err != nil || strings.TrimSpace(string(out)) != pinned {
		t.Fatalf("wrong checkout after rename: %q, %v", out, err)
	}
}

func TestWorkspaceActivity(t *testing.T) {
	proc, workspace := t.TempDir(), t.TempDir()
	live := map[int]bool{20: true}
	writeJob := func(pid, parent, tty int, name, args, cwd string) {
		t.Helper()
		base := filepath.Join(proc, fmt.Sprint(pid))
		if err := os.Mkdir(base, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(cwd, filepath.Join(base, "cwd")); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(base, "cmdline"), []byte(args), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(base, "stat"), fmt.Appendf(nil, "%d (%s) S %d 2 3 %d 5", pid, name, parent, tty), 0600); err != nil {
			t.Fatal(err)
		}
	}
	writeJob(1, 0, 0, "startup.sh", "", workspace)
	writeJob(19, 1, 0, "MainThread", "/usr/lib/code-server/lib/node", workspace)
	writeJob(20, 1, 0, "backend", "", workspace)
	writeJob(21, 20, 0, "codex", "", workspace)
	writeJob(22, 1, 9, "bash", "bash", workspace)
	writeJob(23, 1, 0, "node", "node\x00/usr/lib/code-server/out/node/entry", workspace)
	writeJob(24, 1, 0, "build", "", workspace+"-other")
	if busy, err := activeJobs(proc, workspace, live); err != nil || busy {
		t.Fatal("idle infrastructure is not work")
	}
	writeJob(25, 22, 9, "bash", "bash\x00-c\x00make test", workspace)
	if busy, err := activeJobs(proc, workspace, live); err != nil || !busy {
		t.Fatal("terminal command not counted")
	}
	live[25] = true
	writeJob(27, 1, 0, "node", "node\x00server.mjs", filepath.Join(sourceDir(workspace), "web"))
	if busy, err := activeJobs(proc, workspace, live); err != nil || !busy {
		t.Fatal("source checkout job not counted")
	}
	live[27] = true
	writeJob(26, 1, 0, "node", "node\x00server.mjs", filepath.Join(workspace, ".grasp-spaces/child"))
	if busy, err := activeJobs(proc, workspace, live); err != nil || !busy {
		t.Fatal("detached service not counted")
	}
	if err := os.WriteFile(filepath.Join(proc, "26", "stat"), []byte("truncated"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := activeJobs(proc, workspace, live); err == nil {
		t.Fatal("failed process probe reported a known activity")
	}
	if _, err := activeJobs(filepath.Join(proc, "missing"), workspace, live); err == nil {
		t.Fatal("missing process list reported a known activity")
	}
}

func TestCursorNativeToolsOnlyRemoveManagedServer(t *testing.T) {
	const config = `{"mcpServers":{"grasp-tool":{"command":"grasp-runner"},"custom":{"command":"user-mcp"}},"other":true}`
	home := t.TempDir()
	spec := launchConfig{Env: map[string]string{"AGENT_PROVIDER": "cursor"}, PlatformTools: []byte(`[{"name":"get_history"}]`), Files: []configFile{{Name: "mcp.json", Data: []byte(config)}}}
	for _, want := range []string{`{"mcpServers":{"custom":{"command":"user-mcp"}},"other":true}`, config} {
		if err := spec.install(home, ".cursor"); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(filepath.Join(home, ".cursor", "mcp.json"))
		if err != nil || string(data) != want || string(spec.Files[0].Data) != config {
			t.Fatal("unexpected change to server selection or original overlay")
		}
		spec.PlatformTools = nil
	}
}
