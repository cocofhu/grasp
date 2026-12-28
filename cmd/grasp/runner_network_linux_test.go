package main

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/plugintest"
	"github.com/cocofhu/grasp/link"
	"github.com/cocofhu/grasp/link/linktest"
	workspaceapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/workspace"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	sandboxsettings "github.com/cocofhu/grasp/plugins/sandbox/settings"
)

// Only inventory and the backing driver are synthetic. The pool accepts a
// real WSS registration and routes operation-bound streams to the Runner.
type runnerPool struct {
	registry       link.Registry
	agent          link.Agent
	key, workspace string
}

func (p *runnerPool) control(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer "+p.key {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	const path = "/api/v1/sandboxes/platform"
	binding := p.agent.Binding()
	switch r.URL.Path {
	case path:
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": p.agent.Instance, "name": p.agent.Instance, "status": "running",
			"runnerOnline": p.registry.Connected(binding), "runtimeBinding": binding,
			"workspaceDir": p.workspace, "labels": map[string]string{"grasp.managed": sandboxtest.InstallationID, "grasp.gateway.id": p.agent.Pool},
		})
	case path + link.StreamSuffix:
		link.ServeStream(r.Context(), w, r, binding, func(open link.OpenRequest) (net.Conn, error) {
			open.Connection = p.registry.Generation(r.Context(), binding)
			return p.registry.Request(r.Context(), binding, open)
		})
	default:
		http.NotFound(w, r)
	}
}

func (p *runnerPool) register(w http.ResponseWriter, r *http.Request) {
	a := p.agent
	if r.URL.Path != link.RegistrationPath || r.Header.Get(link.PoolHeader) != a.Pool ||
		r.Header.Get(link.InstanceHeader) != a.Instance || r.Header.Get(link.GenerationHeader) != a.Generation ||
		r.Header.Get("Authorization") != "Bearer "+a.Key {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	linktest.Register(&p.registry, w, r, a.Binding())
}

// Mirror the two sibling mounts that the production binding uses.
func runnerGuestDir(root, location string) string {
	return workspaceapi.GuestDir(filepath.Join(root, "workspace"), location)
}

func prepareRunnerPool(t *testing.T, root string) (*gateway.GatewayClient, func(string, string)) {
	t.Helper()
	p := &runnerPool{key: rand.Text() + rand.Text(), workspace: filepath.Join(root, "workspace")}
	p.agent = link.Agent{Pool: "local", Instance: "platform", Generation: "launch", Key: link.Issue(p.key, "local", "platform")}
	if err := os.Mkdir(p.workspace, 0700); err != nil {
		t.Fatal(err)
	}
	control := httptest.NewServer(http.HandlerFunc(p.control))
	t.Cleanup(control.Close)
	reg := httptest.NewTLSServer(http.HandlerFunc(p.register))
	t.Cleanup(reg.Close)
	t.Cleanup(p.registry.Close)
	ca := base64.StdEncoding.EncodeToString(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: reg.Certificate().Raw}))
	client, err := gateway.NewConfiguredGatewayClient(sandboxsettings.SandboxConfig{Pools: []sandboxsettings.PoolConfig{{
		ID: "local", APIKey: p.key, ControlURL: control.URL,
	}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	bin := filepath.Join(root, "bin")
	if out, err := exec.CommandContext(t.Context(), "tar", "-C", root, "-xzf", os.Getenv("GRASP_RUNTIME_BUNDLE"), "./bin", "./share/backend/web").CombinedOutput(); err != nil {
		t.Fatalf("extract runtime: %v %s", err, out)
	}
	tests, err := os.ReadFile("testdata/registration.py")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "registration.py"), tests, 0600); err != nil {
		t.Fatal(err)
	}
	cli, err := os.ReadFile("testdata/runner-history.py")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "codex"), cli, 0700); err != nil {
		t.Fatal(err)
	}
	return client, func(address, public string) {
		t.Helper()
		launchNetwork(t, root, p.workspace, []string{
			"HOME=" + root, "PATH=" + bin + ":/usr/sbin:/usr/bin:/sbin:/bin", "WORKSPACE_DIR=" + p.workspace,
			"GRASP_PROJECT_RUNTIME=1", "ACP_BRIDGE_PASSWORD=fixture",
			link.PoolEnv + "=" + p.agent.Pool, link.InstanceEnv + "=" + p.agent.Instance,
			link.RunnerKeyEnv + "=" + p.agent.Key, link.GenerationEnv + "=" + p.agent.Generation,
			link.RunnerCAEnv + "=" + ca, link.GatewayEnv + "=wss" + reg.URL[5:] + link.RegistrationPath,
		}, reg.Listener.Addr().String(), address, public, control.Listener.Addr().String())
		sandboxtest.WaitForWithin(t, "Runner WSS registration", 15*time.Second, func() bool { return p.registry.Connected(p.agent.Binding()) })
	}
}

// The child has only loopback and two fixed byte relays. Neither the Server
// API nor the pool control address has a listener in that network namespace.
func launchNetwork(t *testing.T, root, cwd string, env []string, allowed, tools, public, control string) {
	t.Helper()
	dir, err := os.MkdirTemp("", "a3-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	port := func(addr string) string {
		_, p, err := net.SplitHostPort(addr)
		if err != nil || !strings.HasPrefix(addr, "127.0.0.1:") {
			t.Fatalf("expected local endpoint: %s", addr)
		}
		return p
	}
	for _, addr := range []string{allowed, tools} {
		sock := filepath.Join(dir, port(addr))
		cmd := exec.CommandContext(t.Context(), "socat", "UNIX-LISTEN:"+sock+",fork", "TCP4:"+addr)
		startNetworkProcess(t, cmd)
		sandboxtest.WaitFor(t, "local relay", func() bool { _, err := os.Stat(sock); return err == nil })
	}
	const script = `
set -eu
ip link set lo up
test "$(ip -o link show | wc -l)" = 1
for port in "$2" "$3"; do
  socat "TCP4-LISTEN:$port,bind=127.0.0.1,reuseaddr,fork" "UNIX-CONNECT:$1/$port" &
done
for port in "$4" "$5"; do
  if (: >/dev/tcp/127.0.0.1/"$port") 2>/dev/null; then exit 1; fi
done
probe() {
  status=$(curl -q --noproxy '*' --retry 3 --retry-connrefused --max-time 3 -sS -o /dev/null -w '%{http_code}' -X "$1" "http://127.0.0.1:$2$3")
  if [ "$status" != "$4" ]; then echo "$3 returned $status, want $4" >&2; exit 1; fi
}
probe POST "$3" /mcp/sessions/other 401
probe GET "$3" /mcp/sessions/other/references/file "$6"
for path in /api/live /api/installation/maintenance /api/v1/sandboxes /bootstrap/runtime /runner; do
  probe GET "$3" "$path" 404
done
for path in /api/turn/start /api/conversations/other/chat /api/conversations/other/interactions /api/artifacts; do
  probe POST "$3" "$path" 404
done
exec "$HOME/bin/backend" -web "$HOME/share/backend/web" -gin-mode release
`
	referenceStatus := "404"
	if plugintest.Selected("reference/artifact") {
		referenceStatus = "401"
	}
	cmd := exec.CommandContext(t.Context(), "unshare", "--net", "--pid", "--fork", "--mount-proc", "--kill-child", "bash", "-c", script,
		"runner-net", dir, port(allowed), port(tools), port(public), port(control), referenceStatus)
	cmd.Dir, cmd.Env = cwd, env
	startNetworkProcess(t, cmd)
}

func startNetworkProcess(t *testing.T, cmd *exec.Cmd) {
	t.Helper()
	cmd.Stderr = os.Stderr
	cmd.Stdout = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
}
