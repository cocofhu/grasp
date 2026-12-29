// Package managed supervises foreground project commands for one Runner.
package managed

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/cocofhu/grasp/link"
)

type Manager struct {
	mu          sync.Mutex
	epoch, root string
	runs        map[string]*run
	ctx         context.Context
}

type run struct {
	id                       string
	rev                      uint64
	cmd                      *exec.Cmd
	running, failed, stopped bool
	done                     chan struct{}
	log                      *tail
	expires                  time.Time
	previous                 []savedLog
}

func New(ctx context.Context, root string) *Manager {
	m := &Manager{ctx: ctx, epoch: rand.Text(), root: root, runs: make(map[string]*run)}
	go m.expireLogs()
	context.AfterFunc(ctx, func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		for _, r := range m.runs {
			if r.running {
				r.signal(syscall.SIGKILL)
			}
		}
	})
	return m
}

func (m *Manager) Active() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range m.runs {
		if r.running {
			return true
		}
	}
	return false
}

func (m *Manager) Serve(c net.Conn) {
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	var in link.ManagedRequest
	if json.NewDecoder(io.LimitReader(c, 16384)).Decode(&in) != nil {
		return
	}
	_ = json.NewEncoder(c).Encode(m.apply(in))
}

func (m *Manager) apply(in link.ManagedRequest) link.ManagedResult {
	res := link.ManagedResult{Epoch: m.epoch, SupportsModes: true}
	if in.ServiceID == "" || (in.Epoch != "" && in.Epoch != m.epoch) {
		return res
	}
	m.mu.Lock()
	r := m.runs[in.ServiceID]
	if in.Stop && in.Epoch == m.epoch && in.RunID != "" && (r == nil || !r.running && r.rev < in.Revision) {
		r = &run{id: in.RunID, rev: in.Revision}
		m.runs[in.ServiceID] = r
	}
	if in.Start && in.Epoch == m.epoch && in.RunID != "" && m.ctx.Err() == nil && (r == nil || !r.running && r.rev < in.Revision) {
		r = newRun(in, r, time.Now())
		m.runs[in.ServiceID] = r
		err := m.start(in, r)
		if err != nil {
			r.failed = true
			r.expires = time.Now().Add(logRetention)
			_, _ = r.log.Write([]byte(err.Error() + "\n"))
			close(r.done)
		}
	}
	if r == nil || r.id != in.RunID {
		m.mu.Unlock()
		return res
	}
	if in.Stop && r.running {
		if r.signal(syscall.SIGTERM) {
			r.stopped = true
		}
		m.mu.Unlock()
		select {
		case <-r.done:
		case <-time.After(3 * time.Second):
			m.mu.Lock()
			if r.running {
				r.signal(syscall.SIGKILL)
			}
			m.mu.Unlock()
			select {
			case <-r.done:
			case <-time.After(time.Second):
			}
		}
		m.mu.Lock()
	}
	res.RunID = r.id
	res.Running = r.running
	res.Exited = !r.running
	res.Failed = r.failed
	r.describeLogs(in, &res, time.Now())
	m.mu.Unlock()
	if res.Running && in.Port > 0 && validPort(in.Port) {
		res.Ready = health(in)
	}
	return res
}

// Only signal a live group still led by the exact child we launched.
func (r *run) signal(sig syscall.Signal) bool {
	p := r.cmd.Process
	if err := p.Signal(syscall.Signal(0)); err != nil {
		return false
	}
	if group, err := syscall.Getpgid(p.Pid); err == nil && group == p.Pid {
		return syscall.Kill(-group, sig) == nil
	}
	return false
}
func validPort(port int) bool {
	return port > 0 && port <= 65535 && (link.Target{Service: link.Application, Port: uint16(port)}).Valid()
}

func (m *Manager) start(in link.ManagedRequest, r *run) error {
	invalid := errors.New("working directory unavailable")
	if !filepath.IsLocal(in.Repository) || !filepath.IsLocal(in.Directory) || strings.TrimSpace(in.Command) == "" {
		return invalid
	}
	root, err := filepath.EvalSymlinks(m.root)
	if err != nil {
		return invalid
	}
	repo := filepath.Join(root, in.Repository)
	if target, err := filepath.EvalSymlinks(repo); err != nil || target != repo {
		return invalid
	}
	dir, err := filepath.EvalSymlinks(filepath.Join(repo, in.Directory))
	if err != nil || dir != repo && !strings.HasPrefix(dir, repo+"/") {
		return invalid
	}
	if in.Port != 0 {
		if !validPort(in.Port) {
			return errors.New("invalid application port")
		}
		sock, err := net.Listen("tcp", ":"+strconv.Itoa(in.Port))
		if err != nil {
			return errors.New("port unavailable")
		}
		_ = sock.Close()
	}
	cmd := exec.Command("/bin/bash", "-c", in.Command)
	cmd.Dir = dir
	// A nil Env would inherit the entire Runner environment.
	cmd.Env = make([]string, 0, 12)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	for _, key := range []string{"PATH", "HOME", "USER", "LANG", "TERM", "SHELL", "TMPDIR"} {
		if v, ok := os.LookupEnv(key); ok {
			cmd.Env = append(cmd.Env, key+"="+v)
		}
	}
	modes := link.ManagedModes(in.Modes)
	if len(modes) != len(in.Modes) {
		return errors.New("unsupported service environment")
	}
	for key, v := range modes {
		cmd.Env = append(cmd.Env, key+"="+v)
	}
	if in.Port != 0 {
		cmd.Env = append(cmd.Env, "PORT="+strconv.Itoa(in.Port))
	}
	cmd.Stdout = r.log
	cmd.Stderr = r.log
	cmd.WaitDelay = time.Second
	if err := cmd.Start(); err != nil {
		return errors.New("start failed")
	}
	r.cmd = cmd
	r.running = true
	go func() {
		err := cmd.Wait()
		m.mu.Lock()
		defer m.mu.Unlock()
		r.running = false
		r.expires = time.Now().Add(logRetention)
		r.failed = err != nil && !r.stopped
		close(r.done)
	}()
	return nil
}

func health(in link.ManagedRequest) bool {
	addr := "127.0.0.1:" + strconv.Itoa(in.Port)
	if in.HealthPath == "" {
		c, err := net.DialTimeout("tcp", addr, 500*time.Millisecond)
		if err != nil {
			return false
		}
		_ = c.Close()
		return true
	}
	if !strings.HasPrefix(in.HealthPath, "/") {
		return false
	}
	client := http.Client{Timeout: 800 * time.Millisecond, Transport: &http.Transport{DisableKeepAlives: true}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Get("http://" + addr + in.HealthPath)
	if err != nil {
		return false
	}
	_ = resp.Body.Close()
	return resp.StatusCode >= 200 && resp.StatusCode < 300
}

const maxLog = 64 << 10

type tail struct {
	mu      sync.Mutex
	data    []byte
	end     int64
	partial bool
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.end += int64(len(p))
	// A truncated first line may have lost the entire credential prefix.
	if len(p) > maxLog {
		t.partial = p[len(p)-maxLog-1] != '\n'
		t.data = append(t.data[:0], p[len(p)-maxLog:]...)
	} else {
		if cut := len(t.data) + len(p) - maxLog; cut > 0 {
			t.partial = t.data[cut-1] != '\n'
			t.data = t.data[cut:]
		}
		t.data = append(t.data, p...)
	}
	return len(p), nil
}

var secret = regexp.MustCompile(`(?i)(authorization|bearer|password|secret|token|api[_-]?key)[ :=]+[^\r\n]+`)

func (t *tail) read(cursor int64) (string, int64, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	start := t.end - int64(len(t.data))
	gap := cursor < start || cursor > t.end
	if gap {
		cursor = start
	}
	// Mask before slicing so a cursor inside an assignment cannot bypass it.
	masked := secret.ReplaceAllFunc(t.data, func(b []byte) []byte { return []byte(strings.Repeat("*", len(b))) })
	if t.partial {
		for i, b := range masked {
			if b == '\n' {
				break
			}
			masked[i] = '*'
		}
	}
	return string(masked[cursor-start:]), t.end, gap
}
