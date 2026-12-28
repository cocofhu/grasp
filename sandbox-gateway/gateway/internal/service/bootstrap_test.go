package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"sandbox-gateway/internal/driver"

	"github.com/cocofhu/grasp/link"
)

func poolDelivery(t *testing.T, svc *SandboxService, origin, source string) {
	t.Helper()
	d, err := NewDelivery(origin, source)
	if err != nil {
		t.Fatal(err)
	}
	svc.cfg.Delivery = d
	t.Cleanup(d.client.CloseIdleConnections)
}

func receivedBoot(env map[string]string) bool {
	return strings.HasPrefix(env["GRASP_RUNTIME_URL"], "https://pool.invalid/bootstrap/"+env[link.InstanceEnv]+"/full/") &&
		strings.HasPrefix(env["SANDBOX_INJECT_HEADERS"], "Authorization: Bearer ") && !strings.Contains(env["SANDBOX_INJECT_HEADERS"], testBatch().Token)
}

func bootRequest(svc *SandboxService, path, header string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodGet, path, nil)
	r.Header.Set("Authorization", strings.TrimPrefix(header, "Authorization: "))
	w := httptest.NewRecorder()
	svc.BootstrapHandler(w, r)
	return w
}

func TestBootstrapReplicaScope(t *testing.T) {
	svc, drv, st := testService(t)
	batch := testBatch()
	content := "A"
	batch.Files[0].Digest = fmt.Sprintf("%x", sha256.Sum256([]byte(content)))
	path := link.BootReadPath + batch.Grant + "." + batch.Files[0].Digest
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.RequestURI() != path || r.Header.Get("Authorization") != "Bearer "+batch.Token {
			t.Error("unscoped upstream request")
		}
		_, _ = io.WriteString(w, "A")
	}))
	defer source.Close()
	poolDelivery(t, svc, "https://local.invalid", source.URL)
	sb, err := svc.Create(t.Context(), CreateRequest{Bootstrap: batch})
	if err != nil {
		t.Fatal(err)
	}
	waitSvcRunning(t, svc, sb.ID)
	spec := drv.LastCreate()
	route, header := spec.Env["GRASP_RUNTIME_URL"], spec.Env["SANDBOX_INJECT_HEADERS"]
	if strings.Contains(fmt.Sprint(spec.Env), batch.Token) || strings.Contains(sb.SpecJSON, batch.Token) {
		t.Fatal("upstream capability disclosed")
	}
	peer := New(drv, st, svc.cfg)
	manifest := bootRequest(peer, route, header)
	if manifest.Code != 200 || bytes.Contains(manifest.Body.Bytes(), []byte(batch.Token)) || strings.Contains(manifest.Body.String(), source.URL) {
		t.Fatal("bad guest manifest")
	}
	file := route + "/git/" + batch.Files[0].Digest
	if w := bootRequest(peer, file, header); w.Code != 200 || w.Body.String() != content {
		t.Fatal("cross-replica read failed", w.Code)
	}
	for _, bad := range []string{route + "0", file + "0", file + "?url=other", strings.Replace(file, sb.ID, "other", 1), route + "/config/" + batch.Files[0].Digest} {
		if bootRequest(peer, bad, header).Code == 200 {
			t.Fatal("unexpected access")
		}
	}
	if bootRequest(peer, file, "other").Code == 200 {
		t.Fatal("bad token accepted")
	}
	other := svc.cfg
	other.Pool.ID = "other"
	if bootRequest(New(drv, st, other), file, header).Code == 200 {
		t.Fatal("cross-pool access")
	}
	if err := svc.Stop(t.Context(), sb.ID, 1); err != nil {
		t.Fatal(err)
	}
	if err := svc.StartPrepared(t.Context(), sb.ID, driver.StartOptions{Bootstrap: batch}); err != nil {
		t.Fatal(err)
	}
	waitSvcRunning(t, svc, sb.ID)
	next := drv.LastCreate().Env
	if bootRequest(peer, file, header).Code == 200 || bootRequest(peer, file, next["SANDBOX_INJECT_HEADERS"]).Code == 200 ||
		bootRequest(peer, next["GRASP_RUNTIME_URL"], header).Code == 200 {
		t.Fatal("old generation survived cold restore")
	}
}

func TestDeliveryRejectsRedirectCorruptionAndRevocation(t *testing.T) {
	for _, address := range []string{"", "file:///test", "https://user@source", "http://source/path", "http://source?url=x"} {
		if _, err := NewDelivery("http://local", address); err == nil {
			t.Fatal("invalid source accepted")
		}
	}
	for _, code := range []int{200, 302, 401, 404} {
		source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Location", "/other")
			if r.URL.Path == "/other" {
				t.Error("followed redirect")
			}
			w.WriteHeader(code)
			_, _ = io.WriteString(w, "X")
		}))
		d, err := NewDelivery("https://local.invalid", source.URL)
		if err != nil {
			t.Fatal(err)
		}
		b := testBatch()
		data, err := d.read(t.Context(), *b, b.Files[0])
		source.Close()
		if err == nil || data != nil {
			t.Fatalf("returned invalid data on %d", code)
		}
	}
}

func TestBootBindingAndExpiry(t *testing.T) {
	svc := &SandboxService{cfg: Config{Pool: fixturePool()}}
	poolDelivery(t, svc, "https://pool.invalid", "http://source.invalid")
	spec := driver.Spec{ID: "a", Env: map[string]string{}}
	if err := svc.cfg.Pool.attach(spec.ID, spec.Env, map[string]string{"grasp.gateway.id": svc.cfg.Pool.ID}); err != nil {
		t.Fatal(err)
	}
	b := testBatch()
	b.Until = time.Now().Add(time.Second)
	if err := svc.issueBoot(&spec, b, true); err != nil {
		t.Fatal(err)
	}
	original := spec.Env[link.RunnerKeyEnv]
	spec.Env[link.RunnerKeyEnv] = strings.Repeat("z", 40)
	if _, err := svc.cfg.Pool.openBoot(spec); err == nil {
		t.Fatal("changed allocation accepted")
	}
	spec.Env[link.RunnerKeyEnv] = original
	if _, err := svc.cfg.Pool.openBoot(spec); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Until(b.Until))
	if _, err := svc.cfg.Pool.openBoot(spec); err == nil {
		t.Fatal("expired grant accepted")
	}
}

func TestIsolatedPoolBootstrap(t *testing.T) {
	dir := os.Getenv("TEST_BOOT_DIR")
	if dir == "" {
		t.Skip("run sandbox-gateway/scripts/test-pool-bootstrap.sh")
	}
	if os.Getenv("TEST_POSTGRES_DSN") == "" {
		t.Fatal("missing private Postgres socket")
	}
	a, drv, st := testService(t)
	var b *SandboxService
	guest := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Logf("guest GET %s%s", r.Host, r.URL.Path)
		b.BootstrapHandler(w, r)
	}))
	defer guest.Close()
	poolDelivery(t, a, guest.URL, "http://reader.invalid")
	a.cfg.Delivery.client.Transport.(*http.Transport).DialContext = func(ctx context.Context, _, addr string) (net.Conn, error) {
		if addr != "reader.invalid:80" {
			return nil, fmt.Errorf("unexpected upstream %q", addr)
		}
		return (&net.Dialer{}).DialContext(ctx, "unix", filepath.Join(dir, "reader"))
	}
	b = New(drv, st, a.cfg)
	var batch link.Bootstrap
	raw, err := os.ReadFile(filepath.Join(dir, "original"))
	if err != nil || json.Unmarshal(raw, &batch) != nil {
		t.Fatal("missing batch")
	}
	sb, err := a.Create(t.Context(), CreateRequest{Bootstrap: &batch})
	if err != nil {
		t.Fatal(err)
	}
	waitSvcRunning(t, a, sb.ID)
	runImage(t, dir, drv.LastCreate().Env, "original")
	if err := a.Stop(t.Context(), sb.ID, 1); err != nil {
		t.Fatal(err)
	}
	raw, err = os.ReadFile(filepath.Join(dir, "newer"))
	if err != nil || json.Unmarshal(raw, &batch) != nil {
		t.Fatal("missing second batch")
	}
	if err := a.StartPrepared(t.Context(), sb.ID, driver.StartOptions{Bootstrap: &batch}); err != nil {
		t.Fatal(err)
	}
	waitSvcRunning(t, a, sb.ID)
	runImage(t, dir, drv.LastCreate().Env, "newer")
}

func runImage(t *testing.T, dir string, env map[string]string, want string) {
	t.Helper()
	marker := filepath.Join(dir, want+".started")
	cmd := exec.CommandContext(t.Context(), "bash", os.Getenv("TEST_BOOT_SCRIPT"), "fetch")
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "GRASP_RUNTIME_ROOT=" + filepath.Join(dir, "runtime"), "GRASP_IMAGE_LEVEL_FILE=" + os.Getenv("TEST_BOOT_LEVEL"), "GRASP_BOOTSTRAP_ATTEMPTS=1", "MARKER=" + marker}
	for _, k := range []string{"GRASP_RUNTIME_URL", "SANDBOX_INJECT_HEADERS", link.PoolEnv, link.InstanceEnv, link.GenerationEnv, link.RunnerKeyEnv} {
		cmd.Env = append(cmd.Env, k+"="+env[k])
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("guest bootstrap: %v: %s", err, out)
	}
	got, err := os.ReadFile(filepath.Join(dir, "installed", "config"))
	if err != nil || string(got) != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatal(err)
	}
}
