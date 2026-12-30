package projectchat

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"backend/internal/desktop"
)

// A worker owns its private in-memory grant. A replacement has a new Unix
// socket and generation, even on the same chat, fencing stale clients.
type worker struct {
	platform   platformSlot
	cmd        *exec.Cmd
	digest     [sha256.Size]byte
	generation string
	transport  *http.Transport
	token      string
	done       chan struct{}

	// Protected by Manager.mu, together with registry membership.
	idleSince time.Time
	requests  int
}

func (m *Manager) start(id, home, configRoot string, spec launchConfig, dirFD *os.File, digest [sha256.Size]byte) (*worker, error) {
	if err := spec.install(home, configRoot); err != nil {
		return nil, err
	}
	// Bind before fork. The first request can dial while the worker boots.
	dir, err := os.MkdirTemp("", "grasp-bridge-")
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			_ = os.RemoveAll(dir)
		}
	}()
	socket := filepath.Join(dir, "chat.sock")
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: socket, Net: "unix"})
	if err != nil {
		return nil, err
	}
	listener.SetUnlinkOnClose(false)
	defer func() { _ = listener.Close() }()
	file, err := listener.File()
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	w := &worker{digest: digest, generation: m.boot + "." + rand.Text(), token: rand.Text(), done: make(chan struct{})}
	// Credentials are never exposed on the command line or to the other
	// sessions. The private worker token is consumed before starting a CLI.
	w.cmd = exec.Command(m.executable, "-chat-worker", id)
	// Linux switches directories before remapping descriptors in the child.
	// The descriptor is close-on-exec. PWD still names the visible checkout.
	w.cmd.Dir = fmt.Sprintf("/proc/self/fd/%d", dirFD.Fd())
	w.cmd.Env = append(spec.environment(id, home, configRoot), "GRASP_WORKER_GENERATION="+w.generation)
	var tools *toolCatalog
	if len(spec.PlatformTools) > 0 {
		if tools, err = parseCatalog(spec.PlatformTools); err != nil {
			return nil, err
		}
		tools.cache = &m.artifacts
		if err = tools.bindRoot(dirFD, spec.CWD); err != nil {
			return nil, err
		}
		defer func() {
			if err != nil {
				tools.closeRoot()
			}
		}()
		for i, kv := range w.cmd.Env {
			if path, ok := strings.CutPrefix(kv, "PATH="); ok {
				w.cmd.Env[i] = "PATH=" + filepath.Dir(m.executable) + ":" + path
			}
		}
	}
	// Send public schemas once on the private bootstrap pipe. Do not
	// expose them via the environment or rely on its argument size limit.
	w.cmd.Stdin = io.MultiReader(strings.NewReader(w.token+"\n"), bytes.NewReader(spec.PlatformTools))
	w.cmd.Stdout, w.cmd.Stderr = os.Stdout, os.Stderr
	// EOF on the second descriptor also terminates a worker if the
	// supervisor crashes before it can request an orderly shutdown.
	watch, keepAlive, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer func() { _ = watch.Close() }()
	w.cmd.ExtraFiles = []*os.File{file, watch}
	w.cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	w.transport = &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", socket)
		},
	}
	if err = w.cmd.Start(); err != nil {
		_ = keepAlive.Close()
		return nil, err
	}
	var stopMCP func()
	if tools != nil {
		stopMCP, err = w.platform.listen(w.cmd.Process.Pid, tools)
		if err != nil {
			_ = keepAlive.Close()
			_ = w.cmd.Process.Kill()
			_ = w.cmd.Wait()
			return nil, err
		}
	}
	go func() {
		_ = w.cmd.Wait()
		desktop.ReleaseChat(id)
		if stopMCP != nil {
			stopMCP()
		}
		_ = keepAlive.Close()
		w.transport.CloseIdleConnections()
		_ = os.RemoveAll(dir)
		w.platform.clear()
		tools.closeRoot()
		close(w.done)
	}()
	return w, nil
}

func (w *worker) exited() bool {
	select {
	case <-w.done:
		return true
	default:
		return false
	}
}

func (w *worker) stop() {
	if w.exited() {
		return
	}
	w.platform.clear()
	_ = w.cmd.Process.Signal(syscall.SIGTERM)
	select {
	case <-w.done:
	case <-time.After(12 * time.Second):
		_ = syscall.Kill(-w.cmd.Process.Pid, syscall.SIGKILL)
		<-w.done
	}
}

func (w *worker) serve(writer http.ResponseWriter, req *http.Request) {
	proxy := httputil.ReverseProxy{
		Rewrite: func(r *httputil.ProxyRequest) {
			r.Out.URL.Scheme, r.Out.URL.Host = "http", "worker"
			r.Out.Header.Del(platformAuthorization)
			r.Out.Header.Del(platformEndpoint)
			r.Out.Header.Del("Cookie")
			r.Out.Header.Del("Authorization")
			r.Out.Header.Del("X-Grasp-Chat")
			r.Out.Header.Set("X-Grasp-Worker", w.token)
		},
		Transport: w.transport,
	}
	proxy.ServeHTTP(writer, req)
}

// ActivityPath is available only on the authenticated private worker socket.
const ActivityPath = "/internal/activity"

func (w *worker) activity(ctx context.Context) (bool, error) {
	var result struct {
		Busy *bool `json:"busy"`
	}
	if err := w.probe(ctx, ActivityPath, &result); err != nil {
		return false, err
	}
	if result.Busy == nil {
		return false, errors.New("missing busy state")
	}
	return *result.Busy, nil
}

func (w *worker) probe(ctx context.Context, path string, result any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://worker"+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("X-Grasp-Worker", w.token)
	resp, err := w.transport.RoundTrip(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("probe status %d", resp.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(result)
}
