package api

import (
	"crypto/x509"
	"encoding/base64"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"sandbox-gateway/internal/dbtest"
	"sandbox-gateway/internal/driver/fake"
	"sandbox-gateway/internal/service"

	"github.com/cocofhu/grasp/link"
)

// Exercise both directions of the peer hop with the same isolated daemon.
func TestIsolatedSSHReplicaHandoff(t *testing.T) {
	if os.Getenv("TEST_SSHD_BINARY") == "" {
		t.Skip("run test-runner-registration.sh")
	}
	pg, _ := dbtest.Postgres(t)
	roots, drv := x509.NewCertPool(), fake.New()
	a, b := newReplica(t, pg, roots, drv), newReplica(t, pg, roots, drv)
	for n, name := range map[*replica]string{a: "a", b: "b"} {
		if err := n.routes.ConfigureReplicas(name, "a="+a.URL+",b="+b.URL); err != nil {
			t.Fatal(err)
		}
	}
	sb, err := a.svc.Create(t.Context(), service.CreateRequest{WorkspaceDir: "/root/workspace"})
	if err != nil {
		t.Fatal(err)
	}
	waitRunning(t, a.svc, sb.ID)
	env := drv.LastCreate().Env
	agent := link.Agent{Pool: env[link.PoolEnv], Instance: sb.ID, Generation: env[link.GenerationEnv], Key: env[link.RunnerKeyEnv]}
	var switched atomic.Bool
	first := make(chan net.Conn, 1)
	reg := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		holder := a
		if switched.Load() {
			holder = b
		}
		holder.svc.RegisterRunner(w, r)
	}))
	reg.Config.ConnState = func(c net.Conn, state http.ConnState) {
		if state == http.StateHijacked && !switched.Load() {
			first <- c
		}
	}
	reg.StartTLS()
	t.Cleanup(reg.Close)
	port := reg.Listener.Addr().(*net.TCPAddr).Port
	allowPoolOnly(t, port)
	dir := startDaemon(t, agent, reg)
	installTestSSHD(t, dir)
	waitRunner(t, a.svc, agent, true)
	checkRunnerSockets(t, dir, port)
	control := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/handoff" && switched.CompareAndSwap(false, true) {
			_ = (<-first).Close()
			deadline := time.Now().Add(10 * time.Second)
			for time.Now().Before(deadline) {
				route, ok := b.routes.Lookup(r.Context(), agent.Pool, agent.Instance, agent.Binding())
				if ok && route.Origin == "" && b.svc.RunnerOnline(r.Context(), agent.Instance, agent.Binding()) {
					return
				}
				time.Sleep(10 * time.Millisecond)
			}
			http.Error(w, "no new owner", 503)
			return
		}
		entry := b
		if switched.Load() {
			entry = a
		}
		entry.Config.Handler.ServeHTTP(w, r)
	}))
	t.Cleanup(control.Close)
	cmd := exec.CommandContext(t.Context(), os.Getenv("TEST_SERVER_BINARY"), "-test.v", "-test.run=^TestCompiledSSHReplicaHandoff$")
	cmd.Env = []string{"TEST_GUEST_ID=gw_local_" + base64.RawURLEncoding.EncodeToString([]byte(sb.ID)),
		"TEST_RUNNER_CONTROL=" + control.URL, "TEST_POOL_KEY=" + testPoolKey, "TEST_SSH_RUN=" + dir + "/run", "GIN_MODE=release",
		"TEST_POSTGRES_DSN=" + os.Getenv("TEST_POSTGRES_DSN")}
	out, err := cmd.CombinedOutput()
	t.Logf("%s", out)
	if err != nil || !strings.Contains(string(out), "--- PASS: TestCompiledSSHReplicaHandoff") {
		t.Fatal("compiled SSH", err)
	}
	checkRunnerSockets(t, dir, port)
	if b.dials.Load() != 1 || a.dials.Load() != 2 {
		t.Fatalf("peer hops before/after = %d/%d", b.dials.Load(), a.dials.Load())
	}
	t.Log("B -> A before handoff, A -> B twice after, one Runner WSS")
}

func installTestSSHD(t *testing.T, dir string) {
	t.Helper()
	data, err := os.ReadFile(os.Getenv("TEST_SSHD_BINARY"))
	if err != nil {
		t.Fatal(err)
	}
	for _, sub := range []string{"/usr", "/usr/sbin"} {
		if err := os.Mkdir(dir+sub, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(dir+sub, 0755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(dir+"/usr/sbin/sshd", data, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir+"/usr/sbin/sshd", 0755); err != nil {
		t.Fatal(err)
	}
}
