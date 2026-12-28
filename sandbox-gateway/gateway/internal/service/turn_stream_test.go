package service

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cocofhu/grasp/link"
)

// TestTurnStreamHandoff runs the Server test binary and the production
// Runner in separate processes. Only allocation and the native CLI are
// fixtures. Each Gateway has its own registry, DB pool and Redis connection.
func TestTurnStreamHandoff(t *testing.T) {
	runTurnHandoff(t, "TestTurnStreamThroughGateways")
}

func TestTurnDeliveryHandoff(t *testing.T) {
	runTurnHandoff(t, "TestTurnDeliveryThroughGateways")
}

func TestTurnProcessHandoff(t *testing.T) {
	runTurnHandoff(t, "TestTurnProcessesThroughGateways")
}

func runTurnHandoff(t *testing.T, test string) {
	t.Helper()
	a, d := sharedService(t)
	server, runner := turnStreamBinaries(t)
	b := New(d, replicaStore(t), a.cfg)
	sb, err := a.Create(t.Context(), CreateRequest{})
	if err != nil {
		t.Fatal(err)
	}
	waitSvcRunning(t, a, sb.ID)
	agent := runnerIdentity(d.LastCreate().Env)
	var active atomic.Pointer[SandboxService]
	active.Store(a)
	ingress := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		active.Load().RegisterRunner(w, r)
	}))
	defer ingress.Close()
	root := t.TempDir()
	work := filepath.Join(root, "work")
	if err := os.Mkdir(work, 0700); err != nil {
		t.Fatal(err)
	}
	process := startTurnRunner(t, runner, root, work, ingress, agent)
	defer func() { _ = process.Process.Signal(os.Interrupt); _ = process.Wait() }()
	awaitTurnRunner(t, a, agent)
	restart := make(chan struct{}, 1)
	control := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if test == "TestTurnProcessesThroughGateways" && r.Method == http.MethodPost && r.URL.Path == "/restart-runner" {
			restart <- struct{}{}
			w.WriteHeader(http.StatusAccepted)
			return
		}
		if r.Method == http.MethodPost && r.URL.Path == "/handoff" {
			active.Store(b)
			if err := a.Drain(r.Context()); err != nil {
				http.Error(w, err.Error(), 500)
				return
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.URL.Path == "/online" {
			if !b.RunnerOnline(r.Context(), agent.Instance, agent.Binding()) {
				w.WriteHeader(503)
			}
			return
		}
		active.Load().ServeStream(w, r, agent.Instance)
	}))
	defer control.Close()
	cmd := exec.CommandContext(t.Context(), server, "-test.run=^"+test+"$", "-test.v", "-test.timeout=90s")
	cmd.Env = []string{"TEST_POSTGRES_DSN=" + os.Getenv("TEST_POSTGRES_DSN"), "TEST_REDIS_URL=" + os.Getenv("TEST_REDIS_URL"),
		"TEST_TURN_RUNNER=" + runner, "TEST_TURN_GATEWAY=" + control.URL, "TEST_TURN_INSTANCE=" + agent.Instance, "TEST_TURN_BINDING=" + agent.Binding(),
		"TEST_TURN_SECRET=" + a.cfg.Pool.Secret, "TEST_TURN_WORK=" + work, "TEST_TURN_PASSWORD=" + turnPassword,
		"PATH=" + os.Getenv("PATH"), "HOME=" + root, "GOMAXPROCS=3"}
	var output []byte
	finished := make(chan error, 1)
	go func() {
		var runErr error
		output, runErr = cmd.CombinedOutput()
		finished <- runErr
	}()
	select {
	case <-restart:
		// Keep the allocation and Gateway launch identical. Only the
		// supervisor process (and therefore its Workers) must change.
		if err := process.Process.Kill(); err != nil {
			t.Fatal(err)
		}
		_ = process.Wait()
		process = startTurnRunner(t, runner, root, work, ingress, agent)
		err = <-finished
	case err = <-finished:
	}
	t.Logf("Server results\n%s", output)
	if err != nil || active.Load() != b || !b.RunnerOnline(t.Context(), agent.Instance, agent.Binding()) {
		t.Fatal("handoff failed", err)
	}
}

// The Gateway job supplies dedicated databases. Build the two peers from
// the same checkout unless the caller supplied prebuilt binaries (e.g. -race).
func turnStreamBinaries(t *testing.T) (string, string) {
	t.Helper()
	server, runner := os.Getenv("TEST_TURN_SERVER"), os.Getenv("TEST_TURN_RUNNER")
	if server != "" && runner != "" {
		return server, runner
	}
	if server != "" || runner != "" {
		t.Fatal("set both TEST_TURN_SERVER and TEST_TURN_RUNNER")
	}
	root := t.TempDir()
	server, runner = filepath.Join(root, "session.test"), filepath.Join(root, "runner")
	for _, args := range [][]string{
		{"test", "-C", "../../../..", "-c", "-o", server, "./plugins/agent-loop/execution/session"},
		{"build", "-C", "../../../sandbox", "-o", runner, "./cmd/backend"},
	} {
		if out, err := exec.CommandContext(t.Context(), "go", args...).CombinedOutput(); err != nil {
			t.Fatalf("build turn stream peer: %v\n%s", err, out)
		}
	}
	return server, runner
}

var turnPassword = rand.Text()

func startTurnRunner(t *testing.T, path, root, work string, ingress *httptest.Server, agent link.Agent) *exec.Cmd {
	t.Helper()
	web, err := filepath.Abs("../../../sandbox/web")
	if err != nil {
		t.Fatal(err)
	}
	cert := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: ingress.Certificate().Raw})
	cmd := exec.CommandContext(t.Context(), path, "-web", web, "-gin-mode", "release")
	cmd.Dir = work
	cmd.Env = []string{"HOME=" + root, "TMPDIR=" + root, "PATH=" + root + ":/usr/bin:/bin", "WORKSPACE_DIR=" + work, "GRASP_PROJECT_RUNTIME=1",
		"ACP_BRIDGE_PASSWORD=" + turnPassword, "GOMAXPROCS=2", link.GenerationEnv + "=" + agent.Generation, link.PoolEnv + "=" + agent.Pool,
		link.InstanceEnv + "=" + agent.Instance, link.RunnerKeyEnv + "=" + agent.Key, link.RunnerCAEnv + "=" + base64.StdEncoding.EncodeToString(cert),
		link.GatewayEnv + "=wss" + ingress.URL[5:] + link.RegistrationPath}
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	return cmd
}

func awaitTurnRunner(t *testing.T, s *SandboxService, a link.Agent) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	for !s.RunnerOnline(ctx, a.Instance, a.Binding()) {
		select {
		case <-ctx.Done():
			t.Fatal("Runner did not register")
		case <-time.After(20 * time.Millisecond):
		}
	}
}
