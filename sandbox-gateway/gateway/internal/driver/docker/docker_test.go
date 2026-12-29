package docker

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"sandbox-gateway/internal/driver"

	"github.com/cocofhu/grasp/link"
)

// mockRunner records docker CLI invocations and returns canned outputs by
// matching the first argument (subcommand) or a custom matcher.
type mockRunner struct {
	mu       sync.Mutex
	calls    [][]string
	byCmd    map[string]mockResp
	byPrefix map[string]mockResp // first-arg+second-arg key e.g. "inspect|--format"
	fallback mockResp
}

type mockResp struct {
	out string
	err error
}

func newMock() *mockRunner {
	return &mockRunner{byCmd: map[string]mockResp{}, byPrefix: map[string]mockResp{}}
}

func (m *mockRunner) on(cmd string, out string, err error) {
	m.byCmd[cmd] = mockResp{out: out, err: err}
}

func (m *mockRunner) run(ctx context.Context, timeout time.Duration, args ...string) (string, error) {
	_ = ctx
	_ = timeout
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := append([]string(nil), args...)
	m.calls = append(m.calls, cp)
	if len(args) == 0 {
		return m.fallback.out, m.fallback.err
	}
	if r, ok := m.byCmd[args[0]]; ok {
		return r.out, r.err
	}
	return m.fallback.out, m.fallback.err
}

func (m *mockRunner) lastCall() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.calls) == 0 {
		return nil
	}
	return m.calls[len(m.calls)-1]
}

func (m *mockRunner) callsWith(first string) [][]string {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out [][]string
	for _, c := range m.calls {
		if len(c) > 0 && c[0] == first {
			out = append(out, c)
		}
	}
	return out
}

func containsArg(args []string, want string) bool {
	for _, a := range args {
		if a == want {
			return true
		}
	}
	return false
}

func containsPair(args []string, flag, value string) bool {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == flag && args[i+1] == value {
			return true
		}
	}
	return false
}

func TestNewDefaults(t *testing.T) {
	d := New(Options{})
	if d.namePrefix != "sbx-" {
		t.Fatalf("namePrefix=%q", d.namePrefix)
	}
	if d.shmSize != "1g" {
		t.Fatalf("shmSize=%q", d.shmSize)
	}
	if d.run == nil {
		t.Fatal("run should be set")
	}
	if d.Name() != "docker" {
		t.Fatalf("Name=%q", d.Name())
	}
}

func TestNewCustomOptions(t *testing.T) {
	d := New(Options{Network: "net1", NamePrefix: "x-", ShmSize: "2g"})
	if d.network != "net1" || d.namePrefix != "x-" || d.shmSize != "2g" {
		t.Fatalf("opts not applied: %+v", d)
	}
}

func TestCreateArgsHostPathBundleEnvMountsResourcesNetwork(t *testing.T) {
	m := newMock()
	// hostPort for each published port
	m.on("run", "cid", nil)
	m.on("inspect", "running", nil)
	d := New(Options{Network: "sbx-net", NamePrefix: "sbx-", ShmSize: "512m"})
	d.run = m.run

	spec := driver.Spec{
		ID:           "abc123",
		Image:        "img:tag",
		WorkspaceDir: "/ws",
		Env:          map[string]string{"FOO": "bar", "WORKSPACE_DIR": "/wrong"},
		Mounts:       []string{"/host/data:/data:ro"},
		Resources:    driver.Resources{CPUCores: 1.5, MemoryMB: 2048},
		Config: &driver.ConfigInject{
			HostPath:   "/host/cursor",
			ConfigRoot: "/root/.cursor",
		},
	}
	h, err := d.Create(context.Background(), spec)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if h.ID != "abc123" || h.Name != "sbx-abc123" || h.Status != driver.StatusRunning {
		t.Fatalf("handle: %+v", h)
	}

	runs := m.callsWith("run")
	if len(runs) != 1 {
		t.Fatalf("want 1 run call, got %d", len(runs))
	}
	args := runs[0]
	if !containsArg(args, "--privileged") {
		t.Fatalf("missing --privileged (required for DinD): %v", args)
	}
	if !containsArg(args, "--cpus") || !containsArg(args, "1.50") {
		t.Fatalf("missing cpus: %v", args)
	}
	if !containsPair(args, "--memory", "2048m") {
		t.Fatalf("missing memory: %v", args)
	}
	if !containsPair(args, "-e", "WORKSPACE_DIR=/ws") || strings.Count(strings.Join(args, " "), "WORKSPACE_DIR=") != 1 {
		t.Fatalf("expected exactly one authoritative WORKSPACE_DIR: %v", args)
	}
	if containsArg(args, "-p") || containsArg(args, "--publish") || containsArg(args, "-P") {
		t.Fatal("Runner published guest ports")
	}
	if !containsPair(args, "--network", "sbx-net") {
		t.Fatalf("missing network: %v", args)
	}
	if !containsPair(args, "-v", "/host/cursor:/root/.cursor:rw") {
		t.Fatalf("missing hostPath mount: %v", args)
	}
	if !containsPair(args, "-e", "FOO=bar") {
		t.Fatalf("missing env: %v", args)
	}
	if !containsPair(args, "-v", "/host/data:/data:ro") {
		t.Fatalf("missing mounts: %v", args)
	}
	if args[len(args)-1] != "img:tag" {
		t.Fatalf("image last: %v", args)
	}
	if !containsArg(args, "--shm-size=512m") {
		t.Fatalf("shm: %v", args)
	}
}

func TestCreateBootstrapWithPrivateTicketAndDefaultConfigRoot(t *testing.T) {
	m := newMock()
	m.on("run", "cid", nil)
	m.on("inspect", "running", nil)
	d := New(Options{})
	d.run = m.run

	_, err := d.Create(context.Background(), driver.Spec{
		ID:    "b1",
		Image: "img",
		Env:   map[string]string{"GRASP_RUNTIME_URL": "https://pool/bootstrap/test", "SANDBOX_INJECT_HEADERS": "Authorization: Bearer t"},
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	args := m.callsWith("run")[0]
	if !containsPair(args, "-e", "GRASP_RUNTIME_URL=https://pool/bootstrap/test") {
		t.Fatalf("inject: %v", args)
	}
	if strings.Contains(strings.Join(args, " "), "Bearer") || !strings.Contains(strings.Join(args, " "), "--env-file") {
		t.Fatal("expected private ticket file")
	}
	// HostPath with empty ConfigRoot uses /root/.cursor
	m2 := newMock()
	m2.on("run", "cid", nil)
	m2.on("inspect", "running", nil)
	d2 := New(Options{})
	d2.run = m2.run
	_, err = d2.Create(context.Background(), driver.Spec{
		ID: "b2", Image: "img", Config: &driver.ConfigInject{HostPath: "/hp"},
	})
	if err != nil {
		t.Fatalf("Create hostpath: %v", err)
	}
	args2 := m2.callsWith("run")[0]
	if !containsPair(args2, "-v", "/hp:/root/.cursor:rw") {
		t.Fatalf("default root mount: %v", args2)
	}

	if _, err := bootEnvFile("bad\nkey=val"); err == nil {
		t.Fatal("multiline ticket accepted")
	}

}

func TestCreateRunError(t *testing.T) {
	m := newMock()
	m.on("run", "", errors.New("boom"))
	d := New(Options{})
	d.run = m.run
	_, err := d.Create(context.Background(), driver.Spec{ID: "x", Image: "i"})
	if err == nil || !strings.Contains(err.Error(), "docker run") {
		t.Fatalf("want docker run error, got %v", err)
	}
}

func TestStartStopDestroyReinstall(t *testing.T) {
	m := newMock()
	m.on("start", "", nil)
	m.on("stop", "", nil)
	m.on("rm", "", nil)
	m.on("run", "cid", nil)
	m.on("inspect", "running", nil)
	d := New(Options{NamePrefix: "sbx-"})
	d.run = m.run

	if err := d.Start(context.Background(), "id1"); err != nil {
		t.Fatal(err)
	}
	if got := m.lastCall(); got[0] != "start" || got[1] != "sbx-id1" {
		t.Fatalf("start args: %v", got)
	}
	if err := d.Stop(context.Background(), "id1"); err != nil {
		t.Fatal(err)
	}
	if got := m.lastCall(); got[0] != "stop" || got[1] != "sbx-id1" {
		t.Fatalf("stop args: %v", got)
	}
	if err := d.Destroy(context.Background(), "id1"); err != nil {
		t.Fatal(err)
	}
	rms := m.callsWith("rm")
	found := false
	for _, c := range rms {
		if containsArg(c, "-v") && containsArg(c, "sbx-id1") {
			found = true
		}
	}
	if !found {
		t.Fatalf("destroy should rm -f -v: %v", rms)
	}

	if err := d.Reinstall(context.Background(), driver.Spec{
		ID: "id1", Image: "img"}, true); err != nil {
		t.Fatalf("Reinstall: %v", err)
	}
	// preserveData=true → destroy without -v
	var preserveRM []string
	for _, c := range m.callsWith("rm") {
		if containsArg(c, "sbx-id1") && !containsArg(c, "-v") {
			preserveRM = c
		}
	}
	if preserveRM == nil {
		// last rm before recreate should not include -v when preserveData
		// destroyByName(ctx, name, !preserveData) => removeVolumes=false
		all := m.callsWith("rm")
		lastBeforeCreate := all[len(all)-1]
		if containsArg(lastBeforeCreate, "-v") {
			t.Fatalf("preserveData reinstall should not pass -v: %v", all)
		}
	}
}

func TestGetRunningAndStopped(t *testing.T) {
	m := newMock()
	statusOut := "running"
	d := New(Options{})
	d.run = func(ctx context.Context, timeout time.Duration, args ...string) (string, error) {
		m.mu.Lock()
		m.calls = append(m.calls, append([]string(nil), args...))
		m.mu.Unlock()
		if len(args) > 0 && args[0] == "inspect" {
			format := ""
			for i := 0; i+1 < len(args); i++ {
				if args[i] == "--format" {
					format = args[i+1]
				}
			}
			if strings.Contains(format, "State.Status") {
				return statusOut, nil
			}
			return "8765/tcp=30100\n22/tcp=30101\n", nil
		}
		return "", nil
	}

	h, err := d.Get(context.Background(), "x")
	if err != nil {
		t.Fatal(err)
	}
	if h.Status != driver.StatusRunning {
		t.Fatalf("status=%s", h.Status)
	}

	statusOut = "exited"
	h2, err := d.Get(context.Background(), "x")
	if err != nil {
		t.Fatal(err)
	}
	if h2.Status != driver.StatusStopped {
		t.Fatalf("stopped status=%s", h2.Status)
	}
}

func TestListParsing(t *testing.T) {
	m := newMock()
	m.on("ps", "gw-fixture-aaa\trunning\t2024-01-02 03:04:05 +0000 UTC\ngw-fixture-bbb\texited\t\n  \nbadline\ngw-fixture-ccc\tcreated\t2024-01-02 03:04:05 +0000 UTC\nsbx-old\trunning\nforeign-gw-fixture-outside\trunning\ngw-fixture-\trunning\n", nil)
	d := New(Options{NamePrefix: "gw-fixture-"})
	d.run = m.run
	list, err := d.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 3 {
		t.Fatalf("want 3 handles, got %d: %+v", len(list), list)
	}
	byID := map[string]driver.Status{}
	for _, h := range list {
		byID[h.ID] = h.Status
	}
	if byID["aaa"] != driver.StatusRunning || byID["bbb"] != driver.StatusStopped || byID["ccc"] != driver.StatusPending {
		t.Fatalf("states: %v", byID)
	}
	for _, h := range list {
		if h.ID == "aaa" && h.CreatedAt.IsZero() {
			t.Fatal("expected CreatedAt for aaa")
		}
	}
	ps := m.callsWith("ps")[0]
	if !containsPair(ps, "--filter", "name=gw-fixture-") {
		t.Fatalf("filter: %v", ps)
	}
}

func TestListError(t *testing.T) {
	m := newMock()
	m.on("ps", "", errors.New("fail"))
	d := New(Options{})
	d.run = m.run
	_, err := d.List(context.Background())
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestStatusNotFound(t *testing.T) {
	m := newMock()
	m.on("inspect", "", errors.New("No such object"))
	d := New(Options{})
	d.run = m.run
	st, err := d.Status(context.Background(), "missing")
	if err != nil {
		t.Fatal(err)
	}
	if st != driver.StatusNotFound {
		t.Fatalf("got %s", st)
	}
}

func TestMapState(t *testing.T) {
	cases := map[string]driver.Status{
		"running":    driver.StatusRunning,
		"created":    driver.StatusPending,
		"restarting": driver.StatusPending,
		"paused":     driver.StatusPending,
		"exited":     driver.StatusStopped,
		"dead":       driver.StatusStopped,
		"stopped":    driver.StatusStopped,
		"":           driver.StatusNotFound,
		"not_found":  driver.StatusNotFound,
		"weird":      driver.StatusStopped,
	}
	for in, want := range cases {
		if got := mapState(in); got != want {
			t.Fatalf("mapState(%q)=%s want %s", in, got, want)
		}
	}
}

func TestDestroyWithoutVolumes(t *testing.T) {
	m := newMock()
	m.on("rm", "", nil)
	d := New(Options{})
	d.run = m.run
	if err := d.destroyByName(context.Background(), "sbx-z", false); err != nil {
		t.Fatal(err)
	}
	args := m.lastCall()
	if containsArg(args, "-v") {
		t.Fatalf("should not include -v: %v", args)
	}
}

func TestDestroyNoSuchContainer(t *testing.T) {
	m := newMock()
	m.on("rm", "", fmt.Errorf("Error: No such container: sbx-gone"))
	d := New(Options{})
	d.run = m.run
	if err := d.Destroy(context.Background(), "gone"); err != nil {
		t.Fatalf("missing container should be ok: %v", err)
	}
}

// TestPackageLevelRun exercises the real docker CLI helper. Docker may or may
// not be available; both success and error paths cover run().
func TestPackageLevelRun(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := run(ctx, 1500*time.Millisecond, "version", "--format", "{{.Server.Version}}")
	if err != nil {
		// Common when docker is missing or the daemon is unreachable.
		if out != "" && !strings.Contains(err.Error(), out) {
			t.Logf("run error with stdout %q: %v", out, err)
		}
		return
	}
	if strings.TrimSpace(out) == "" {
		t.Fatal("expected non-empty docker version output")
	}
}

func TestPackageLevelRunError(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	_, err := run(ctx, 200*time.Millisecond, "this-subcommand-does-not-exist-xyz")
	if err == nil {
		t.Fatal("expected error from unknown docker subcommand")
	}
}

func TestLogsTailAndEmpty(t *testing.T) {
	m := newMock()
	m.on("logs", "[boot] ok", nil)
	d := New(Options{NamePrefix: "sbx-"})
	d.run = m.run

	out, err := d.Logs(context.Background(), "abc", 100)
	if err != nil || out != "[boot] ok" {
		t.Fatalf("Logs: %q err=%v", out, err)
	}
	args := m.lastCall()
	if len(args) < 4 || args[0] != "logs" || args[1] != "--tail" || args[2] != "100" || args[3] != "sbx-abc" {
		t.Fatalf("logs args=%v", args)
	}

	// Default tail when <= 0.
	m.on("logs", "", nil)
	if _, err := d.Logs(context.Background(), "abc", 0); err != nil {
		t.Fatalf("empty logs: %v", err)
	}
	args = m.lastCall()
	if !containsPair(args, "--tail", "5000") {
		t.Fatalf("default tail missing: %v", args)
	}

	m.on("logs", "", errors.New("Error: No such container: sbx-missing"))
	if _, err := d.Logs(context.Background(), "missing", 10); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("want not found, got %v", err)
	}
}

func TestImagePresentAndPull(t *testing.T) {
	m := newMock()
	d := New(Options{})
	d.run = m.run

	m.on("image", "", errors.New("Error: No such image: missing:tag"))
	present, err := d.ImagePresent(context.Background(), "missing:tag")
	if err != nil || present {
		t.Fatalf("present=%v err=%v", present, err)
	}
	if len(m.callsWith("image")) != 1 {
		t.Fatalf("want image inspect call: %v", m.calls)
	}

	m.on("image", `[{"Id":"sha256:abc"}]`, nil)
	present, err = d.ImagePresent(context.Background(), "local:tag")
	if err != nil || !present {
		t.Fatalf("present=%v err=%v", present, err)
	}

	m.on("pull", "pulled", nil)
	if err := d.PullImage(context.Background(), "ghcr.io/x:1"); err != nil {
		t.Fatal(err)
	}
	pulls := m.callsWith("pull")
	if len(pulls) != 1 || pulls[0][1] != "ghcr.io/x:1" {
		t.Fatalf("pull calls: %v", pulls)
	}
}

func TestPullImageEmpty(t *testing.T) {
	d := New(Options{})
	if err := d.PullImage(context.Background(), "  "); err == nil {
		t.Fatal("want empty image error")
	}
	if _, err := d.ImagePresent(context.Background(), ""); err == nil {
		t.Fatal("want empty image error")
	}
}

// Docker drops port mappings on exit. The caller should see what stopped
// the workload, even if the daemon can only return part of the diagnostics.
func TestCreateReportsEarlyExitBeforeCleaningUp(t *testing.T) {
	unavailable := errors.New("diagnostic unavailable")
	for _, tc := range []struct {
		name             string
		codeErr, logsErr error
		logs, want       string
	}{
		{"exit and logs", nil, nil, "bootstrap failed\n", "exit 23: bootstrap failed"},
		{"empty logs", nil, nil, " \n", "exit 23"},
		{"logs unavailable", nil, unavailable, "", "exit 23"},
		{"exit code unavailable", unavailable, nil, "", "container stopped"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := New(Options{})
			removed := false
			d.run = func(_ context.Context, _ time.Duration, args ...string) (string, error) {
				if removed {
					t.Fatalf("docker command after cleanup: %v", args)
				}
				switch args[0] {
				case "run":
					return "container-id", nil
				case "inspect":
					switch inspectFormat(args) {
					case "{{.State.Status}}":
						return "exited", nil
					case "{{.State.ExitCode}}":
						return "23\n", tc.codeErr
					default:
						return "", errors.New("port mapping disappeared")
					}
				case "logs":
					if !containsPair(args, "--tail", "20") {
						t.Fatalf("unbounded startup log request: %v", args)
					}
					return tc.logs, tc.logsErr
				case "rm":
					removed = true
					return "", nil
				default:
					t.Fatalf("unexpected docker command: %v", args)
					return "", nil
				}
			}
			_, err := d.Create(t.Context(), driver.Spec{ID: "exited", Image: "fixture"})
			if err == nil || !strings.HasSuffix(err.Error(), tc.want) || !removed {
				t.Fatalf("create error = %v, removed = %v", err, removed)
			}
		})
	}
}

func inspectFormat(args []string) string {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == "--format" {
			return args[i+1]
		}
	}
	return ""
}

func TestReinstallGenerationOnContainer(t *testing.T) {
	mock := newMock()
	d := New(Options{})
	d.run = mock.run
	spec := driver.Spec{ID: "abc", Image: "test", ReinstallID: "replacement"}
	if err := d.Reinstall(t.Context(), spec, true); err != nil {
		t.Fatal(err)
	}
	if args := mock.callsWith("run"); len(args) != 1 || !containsPair(args[0], "--label", "sandbox-gateway.io/reinstall=replacement") {
		t.Fatal("missing replacement label")
	}
	mock.on("inspect", "replacement\n", nil)
	if got, err := d.ReinstallID(t.Context(), spec.ID); err != nil || got != spec.ReinstallID {
		t.Fatal(got, err)
	}
	for _, msg := range []string{"No such container", "Error: No such object: abc"} {
		mock.on("inspect", "", errors.New(msg))
		if got, err := d.ReinstallID(t.Context(), spec.ID); err != nil || got != "" {
			t.Fatal(got, err)
		}
		if st, err := d.Status(t.Context(), spec.ID); err != nil || st != driver.StatusNotFound {
			t.Fatal(st, err)
		}
	}
	mock.on("inspect", "", errors.New("daemon unavailable"))
	if _, err := d.ReinstallID(t.Context(), spec.ID); err == nil {
		t.Fatal("a failed lookup does not confirm a missing container")
	}
}

func TestTmpfsAccountingUsesLauncherMounts(t *testing.T) {
	const dir = "/root/my workspace"
	for _, tc := range []struct {
		name   string
		mounts []string
		config *driver.ConfigInject
		want   string
	}{
		{"container only", nil, nil, dir},
		{"named volume", []string{"shared:" + dir}, nil, ""},
		{"parent bind", []string{"/data:/root"}, nil, ""},
		{"host config", nil, &driver.ConfigInject{HostPath: "/data", ConfigRoot: dir}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := newMock()
			m.on("run", "cid", nil)
			m.on("inspect", "running", nil)
			d := New(Options{})
			d.run = m.run
			spec := driver.Spec{ID: "test", Image: "test", WorkspaceDir: dir, Mounts: tc.mounts, Config: tc.config, Env: map[string]string{link.TmpfsWorkspaceEnv: dir}}
			if _, err := d.Create(t.Context(), spec); err != nil {
				t.Fatal(err)
			}
			args := m.callsWith("run")[0]
			key := link.TmpfsWorkspaceEnv + "="
			if !containsPair(args, "-e", key+tc.want) || strings.Count(strings.Join(args, " "), key) != 1 {
				t.Fatalf("wrong tmpfs workspace in %v", args)
			}
		})
	}
}
