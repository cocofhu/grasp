package api

import (
	"encoding/base64"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cocofhu/grasp/link"
)

func TestIsolatedPoolRegistration(t *testing.T) {
	if os.Getenv("TEST_RUNNER_BINARY") == "" {
		t.Skip("run test-runner-registration.sh")
	}
	router, svc, a := runnerAllocation(t)
	control := httptest.NewServer(router)
	defer control.Close()
	var upgrades atomic.Int32
	conns := make(chan net.Conn, 4)
	resume := make(chan struct{})
	registration := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if upgrades.Load() == 1 {
			select {
			case <-resume:
			case <-r.Context().Done():
				return
			}
		}
		svc.RegisterRunner(w, r)
	}))
	registration.Config.ConnState = func(c net.Conn, state http.ConnState) {
		if state == http.StateHijacked {
			upgrades.Add(1)
			conns <- c
		}
	}
	registration.StartTLS()
	defer registration.Close()
	port := registration.Listener.Addr().(*net.TCPAddr).Port
	allowPoolOnly(t, port)
	dir := startDaemon(t, a, registration)
	for round := int32(1); round <= 2; round++ {
		var conn net.Conn
		select {
		case conn = <-conns:
		case <-time.After(10 * time.Second):
			t.Fatal("missing registration")
		}
		waitRunner(t, svc, a, true)
		checkRunnerRefusals(t, svc, a)
		exerciseServers(t, control.URL, a.Instance, false)
		checkRunnerSockets(t, dir, port)
		if upgrades.Load() != round {
			t.Fatal("unexpected WSS count", upgrades.Load())
		}
		t.Logf("pool upgrades=%d active_wss=1 tcp_listen=0 unix_api=1", round)
		if round == 1 {
			_ = conn.Close()
			waitRunner(t, svc, a, false)
			exerciseServers(t, control.URL, a.Instance, true)
			close(resume)
		}
	}
}

func allowPoolOnly(t *testing.T, port int) {
	t.Helper()
	ns, err := os.Readlink("/proc/self/ns/net")
	outer := os.Getenv("TEST_OUTER_NETNS")
	ifs, e := net.Interfaces()
	if err != nil || e != nil || outer == "" || outer == ns || len(ifs) != 1 || ifs[0].Name != "lo" {
		t.Fatal("requires an isolated loopback namespace")
	}
	filter := exec.Command("nft", "-f", "-")
	filter.Stdin = strings.NewReader(fmt.Sprintf(`table inet runner_test {
 chain guest {
  type filter hook output priority 0; policy accept;
  meta skuid 60001 ip daddr 127.0.0.1 tcp dport %d counter accept
  meta skuid 60001 counter reject
 }
}
`, port))
	if out, err := filter.CombinedOutput(); err != nil {
		t.Fatalf("pool filter: %v %s", err, out)
	}
}

func startDaemon(t *testing.T, a link.Agent, s *httptest.Server) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.Mkdir(dir+"/run", 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chown(dir+"/run", 60001, 60001); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0711); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Getenv("TEST_RUNNER_BINARY"), "-test.run=^TestIsolatedRunner$")
	cmd.Env = []string{"PATH=/usr/sbin", "TEST_RUNNER_ROOT=" + dir, link.PoolEnv + "=" + a.Pool, link.InstanceEnv + "=" + a.Instance, link.RunnerKeyEnv + "=" + a.Key, link.GenerationEnv + "=" + a.Generation, link.RunnerCAEnv + "=" + registrationCA(s), link.GatewayEnv + "=wss" + s.URL[5:] + link.RegistrationPath}
	cmd.Stderr = os.Stderr
	cmd.Stdout = os.Stdout
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Signal(os.Interrupt)
		if err := cmd.Wait(); err != nil {
			t.Error(err)
		}
	})
	return dir
}

func exerciseServers(t *testing.T, url, id string, offline bool) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), os.Getenv("TEST_SERVER_BINARY"), "-test.v", "-test.run=^Test(PoolTraffic|NoMachineRegistration)$")
	cmd.Env = []string{"TEST_GUEST_ID=gw_local_" + base64.RawURLEncoding.EncodeToString([]byte(id)), "TEST_RUNNER_CONTROL=" + url, "TEST_POOL_KEY=" + testPoolKey}
	if offline {
		cmd.Env = append(cmd.Env, "TEST_OFFLINE=1")
	}
	out, err := cmd.CombinedOutput()
	t.Logf("offline=%v %s", offline, out)
	if err != nil || !strings.Contains(string(out), "--- PASS: TestPoolTraffic") {
		t.Fatal("Server traffic", err)
	}
}

func checkRunnerSockets(t *testing.T, dir string, port int) {
	t.Helper()
	active := 0
	for _, proto := range []string{"tcp", "tcp6", "udp", "udp6"} {
		data, err := os.ReadFile("/proc/self/net/" + proto)
		if err != nil {
			t.Fatal(err)
		}
		for line := range strings.SplitSeq(string(data), "\n") {
			f := strings.Fields(line)
			if len(f) < 10 || f[7] != "60001" {
				continue
			}
			if f[3] == "0A" || strings.HasPrefix(proto, "udp") {
				t.Fatal("unexpected guest socket", line)
			}
			if f[3] == "01" {
				if f[2] != "0100007F:"+strings.ToUpper(strconv.FormatInt(int64(port), 16)) {
					t.Fatal("unexpected outbound peer", line)
				}
				active++
			}
		}
	}
	private, err := filepath.Glob(dir + "/run/grasp-*/api.sock")
	if err != nil || active != 1 || len(private) != 1 {
		t.Fatal("guest sockets", active, private, err)
	}
}

// Exercise the real Server and daemon without giving the Runner network
// access to either control listener or to the second replica.
func TestIsolatedReplicaForward(t *testing.T) {
	if os.Getenv("TEST_RUNNER_BINARY") == "" {
		t.Skip("run test-runner-registration.sh")
	}
	p := newRunnerPool(t)
	reg := httptest.NewTLSServer(http.HandlerFunc(p.a.svc.RegisterRunner))
	t.Cleanup(reg.Close)
	port := reg.Listener.Addr().(*net.TCPAddr).Port
	allowPoolOnly(t, port)
	dir := startDaemon(t, p.agent, reg)
	waitRunner(t, p.a.svc, p.agent, true)
	for _, node := range []*replica{p.a, p.b} {
		// The Server uses private loopback HTTP. Peer upgrades use HTTPS.
		control := httptest.NewServer(node.Config.Handler)
		t.Cleanup(control.Close)
		exerciseServers(t, control.URL, p.agent.Instance, false)
		checkRunnerSockets(t, dir, port)
	}
	direct, forwarded := len(p.a.requests)-len(p.b.requests), len(p.b.requests)
	if direct == 0 || forwarded == 0 || int(p.b.dials.Load()) != forwarded || p.a.dials.Load() != 0 {
		t.Fatal("unexpected routing", direct, forwarded, p.a.dials.Load(), p.b.dials.Load())
	}
	t.Logf("direct=%d forwarded=%d holder_dials=0 active_wss=1", direct, forwarded)
}
