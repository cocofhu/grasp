package api

import (
	"context"
	"crypto/x509"
	"encoding/base64"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"sandbox-gateway/internal/dbtest"
	"sandbox-gateway/internal/driver/fake"
	"sandbox-gateway/internal/service"

	"github.com/cocofhu/grasp/link"
)

type interactiveGuest struct {
	agent            link.Agent
	root             string
	first            chan net.Conn
	moved            atomic.Bool
	editor, terminal atomic.Int32
}

type registrationSocket struct{}

func TestIsolatedInteractiveHandoff(t *testing.T) {
	if os.Getenv("TEST_EDITOR_BINARY") == "" {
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
	guests := []*interactiveGuest{newInteractiveGuest(t, a, drv), newInteractiveGuest(t, a, drv)}
	reg := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for _, g := range guests {
			if r.Header.Get(link.InstanceHeader) != g.agent.Instance {
				continue
			}
			if g.moved.Load() {
				b.svc.RegisterRunner(w, r)
			} else {
				g.first <- r.Context().Value(registrationSocket{}).(net.Conn)
				a.svc.RegisterRunner(w, r)
			}
			return
		}
		http.NotFound(w, r)
	}))
	reg.Config.ConnContext = func(ctx context.Context, c net.Conn) context.Context {
		return context.WithValue(ctx, registrationSocket{}, c)
	}
	reg.StartTLS()
	t.Cleanup(reg.Close)
	allowPoolOnly(t, reg.Listener.Addr().(*net.TCPAddr).Port)
	for _, g := range guests {
		g.root = startDaemon(t, g.agent, reg)
		installTestSSHD(t, g.root)
		installTestEditor(t, g.root)
		waitRunner(t, a.svc, g.agent, true)
	}
	control := httptest.NewServer(interactiveControl(t, guests, a, b))
	t.Cleanup(control.Close)
	runInteractiveServer(t, guests, control.URL)
	for _, g := range guests {
		if !g.moved.Load() || g.editor.Load() != 0 || g.terminal.Load() != 0 {
			t.Fatal("guest did not switch or retained streams", g.agent.Instance)
		}
	}
	if a.dials.Load() == 0 || b.dials.Load() == 0 {
		t.Fatal("both directions must use peer forwarding")
	}
	t.Logf("B -> A %d, A -> B %d, no active IDE or terminal streams", b.dials.Load(), a.dials.Load())
}

func newInteractiveGuest(t *testing.T, a *replica, drv *fake.Driver) *interactiveGuest {
	t.Helper()
	sb, err := a.svc.Create(t.Context(), service.CreateRequest{WorkspaceDir: "/root/workspace"})
	if err != nil {
		t.Fatal(err)
	}
	waitRunning(t, a.svc, sb.ID)
	env := drv.LastCreate().Env
	return &interactiveGuest{first: make(chan net.Conn, 1), agent: link.Agent{Pool: env[link.PoolEnv], Instance: sb.ID, Generation: env[link.GenerationEnv], Key: env[link.RunnerKeyEnv]}}
}

func interactiveControl(t *testing.T, guests []*interactiveGuest, a, b *replica) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for i, g := range guests {
			if r.URL.Path == "/handoff/"+strconv.Itoa(i) {
				g.move(w, r, b)
				return
			}
			if !strings.HasPrefix(r.URL.Path, "/api/v1/sandboxes/"+g.agent.Instance+"/") {
				continue
			}
			if strings.HasSuffix(r.URL.Path, link.StreamSuffix) {
				count := g.streamCounter(r)
				if count == nil {
					t.Error("unexpected service, binding or port")
					w.WriteHeader(http.StatusForbidden)
					return
				}
				count.Add(1)
				defer count.Add(-1)
			}
			entry := b
			if g.moved.Load() {
				entry = a
			}
			entry.Config.Handler.ServeHTTP(w, r)
			return
		}
		b.Config.Handler.ServeHTTP(w, r)
	})
}

func (g *interactiveGuest) streamCounter(r *http.Request) *atomic.Int32 {
	if r.Header.Get(link.BindingHeader) != g.agent.Binding() || r.Header.Get("Grasp-Port") != "0" {
		return nil
	}
	switch r.Header.Get("Grasp-Service") {
	case strconv.Itoa(int(link.Terminal)):
		return &g.terminal
	case strconv.Itoa(int(link.IDE)):
		return &g.editor
	}
	return nil
}

func (g *interactiveGuest) move(w http.ResponseWriter, r *http.Request, b *replica) {
	if g.terminal.Load() != 1 || g.editor.Load() != 1 || !g.moved.CompareAndSwap(false, true) {
		http.Error(w, "expected both streams", 409)
		return
	}
	_ = (<-g.first).Close()
	a := g.agent
	deadline := time.Now().Add(12 * time.Second)
	for time.Now().Before(deadline) {
		route, ok := b.routes.Lookup(r.Context(), a.Pool, a.Instance, a.Binding())
		if ok && route.Origin == "" && b.svc.RunnerOnline(r.Context(), a.Instance, a.Binding()) && g.terminal.Load() == 0 && g.editor.Load() == 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	http.Error(w, "handoff or release incomplete", 503)
}

func runInteractiveServer(t *testing.T, guests []*interactiveGuest, url string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), os.Getenv("TEST_SERVER_BINARY"), "-test.v", "-test.run=^TestCompiledInteractiveHandoff$")
	cmd.Env = []string{"TEST_RUNNER_CONTROL=" + url, "TEST_POOL_KEY=" + testPoolKey, "GIN_MODE=release", "TEST_POSTGRES_DSN=" + os.Getenv("TEST_POSTGRES_DSN")}
	for i, g := range guests {
		suffix := strconv.Itoa(i)
		cmd.Env = append(cmd.Env, "TEST_GUEST_"+suffix+"=gw_local_"+base64.RawURLEncoding.EncodeToString([]byte(g.agent.Instance)), "TEST_RUN_"+suffix+"="+g.root+"/run")
	}
	out, err := cmd.CombinedOutput()
	t.Logf("%s", out)
	if err != nil || !strings.Contains(string(out), "--- PASS: TestCompiledInteractiveHandoff") {
		t.Fatal("compiled interactive server", err)
	}
}

// exec.Cmd opens /dev/null for the editor's unconnected stdin. A read-only
// empty file is sufficient in the otherwise empty test root.
func installTestEditor(t *testing.T, root string) {
	t.Helper()
	if err := os.Mkdir(root+"/dev", 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(root+"/dev", 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(root+"/dev/null", nil, 0444); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(root+"/dev/null", 0444); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(os.Getenv("TEST_EDITOR_BINARY"))
	if err != nil {
		t.Fatal(err)
	}
	editor := root + "/usr/sbin/code-server"
	if err := os.WriteFile(editor, data, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(editor, 0755); err != nil {
		t.Fatal(err)
	}
}
