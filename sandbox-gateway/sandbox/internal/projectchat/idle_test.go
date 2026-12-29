package projectchat

import (
	"crypto/sha256"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/link"
)

type idleProbe func(*http.Request) string

func (p idleProbe) RoundTrip(req *http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(p(req)))}, nil
}

// Use real child PIDs and shutdown. Only the private activity endpoint is
// simulated so a test can interleave requests with the final probe.
func idleWorker(t *testing.T, m *Manager, id string, probe idleProbe) *worker {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "sleep", "60")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	w := &worker{cmd: cmd, generation: id + ".1", done: make(chan struct{}), transport: &http.Transport{}}
	w.transport.RegisterProtocol("http", probe)
	go func() {
		_ = cmd.Wait()
		close(w.done)
	}()
	m.chats[id] = w
	t.Cleanup(w.stop)
	return w
}

func TestIdleReleasesOnlyEligibleChat(t *testing.T) {
	t.Setenv("SANDBOX_CHAT_IDLE_TIMEOUT", "1s")
	m, err := New(t.TempDir(), "fixture")
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	ready := idleProbe(func(req *http.Request) string {
		if req.URL.RequestURI() != ActivityPath+"?idle=1" {
			t.Errorf("unexpected probe: %s", req.URL)
		}
		return `{"releasable":true}`
	})
	a := idleWorker(t, m, "a", ready)
	b := idleWorker(t, m, "b", ready)
	_, finish := m.acquire("b", httptest.NewRequest("GET", link.TurnStartPath, nil))
	defer finish()
	go m.watchIdle("a", a)
	go m.watchIdle("b", b)
	select {
	case <-a.done:
	case <-time.After(10 * time.Second):
		t.Fatal("idle worker was not stopped")
	}
	if m.lookup("a") != nil || m.lookup("b") != b || b.exited() {
		t.Fatal("releasing a affected an active chat")
	}
}

func TestIdleNeedsContinuousConfirmation(t *testing.T) {
	m, err := New(t.TempDir(), "fixture")
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	var result string
	w := idleWorker(t, m, "a", func(*http.Request) string { return result })
	for _, value := range []string{`{"releasable":false}`, `{"busy":false}`, "invalid"} {
		result = value
		w.idleSince = time.Now().Add(-m.idleTimeout)
		m.checkIdle("a", w)
		if !w.idleSince.IsZero() || w.exited() {
			t.Fatalf("unsafe release after %s", value)
		}
		result = `{"releasable":true}`
		m.checkIdle("a", w)
		m.checkIdle("a", w)
		if w.idleSince.IsZero() || w.exited() {
			t.Fatal("expected a fresh idle window")
		}
	}
	w.idleSince = time.Now().Add(-m.idleTimeout)
	_, done := m.acquire("a", httptest.NewRequest("GET", "/api/events", nil))
	m.checkIdle("a", w)
	if w.exited() {
		t.Fatal("active request lost its worker")
	}
	done()
	m.checkIdle("a", w)
	if !w.exited() {
		t.Fatal("read-only polling kept the worker alive")
	}
}

func TestIdleRechecksAfterProbe(t *testing.T) {
	for _, action := range []string{"rebind", "turn", "replace"} {
		t.Run(action, func(t *testing.T) {
			m, err := New(t.TempDir(), "fixture")
			if err != nil {
				t.Fatal(err)
			}
			defer m.Close()
			body, err := json.Marshal(launchConfig{CWD: m.workspace, Env: map[string]string{"AGENT_PROVIDER": "codex"}})
			if err != nil {
				t.Fatal(err)
			}
			var expected *worker
			w := idleWorker(t, m, "a", func(*http.Request) string {
				switch action {
				case "rebind":
					finish, err := m.beginChange(t.Context(), "a")
					if err != nil {
						t.Fatal(err)
					}
					defer finish()
					if got, err := m.bind(t.Context(), "a", body); err != nil || got != expected {
						t.Fatalf("binding not reused: %v", err)
					}
				case "turn":
					_, end := m.acquire("a", httptest.NewRequest("GET", link.TurnStartPath, nil))
					end()
				case "replace":
					expected = idleWorker(t, m, "a", nil)
				}
				return `{"releasable":true}`
			})
			expected = w
			w.digest = sha256.Sum256(body)
			w.idleSince = time.Now().Add(-m.idleTimeout)
			m.checkIdle("a", w)
			if m.lookup("a") != expected || expected.exited() {
				t.Fatal("stale probe removed the current worker")
			}
		})
	}
}
