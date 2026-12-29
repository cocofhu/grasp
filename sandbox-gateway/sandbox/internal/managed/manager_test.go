package managed

import (
	"net"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/link"
)

func TestReceiptFence(t *testing.T) {
	m := New(t.Context(), t.TempDir())
	defer func() {
		if m.Active() {
			t.Error("process leaked")
		}
	}()
	q := link.ManagedRequest{ServiceID: "api", Epoch: m.epoch, Start: true, Revision: 1, RunID: "a", Repository: ".", Directory: ".", Command: "echo token=private; echo ready; exec sleep 10"}
	if !m.apply(q).Running || !m.apply(q).Running {
		t.Fatal("expected one live receipt")
	}
	q.Start = false
	q.Logs = true
	for i := 0; i < 100; i++ {
		result := m.apply(q)
		if strings.Contains(result.Log, "ready") {
			if strings.Contains(result.Log, "private") {
				t.Fatal("unmasked")
			}
			q.Cursor = result.Next
			if m.apply(q).Log != "" {
				t.Fatal("replayed log")
			}
			break
		}
		if i == 99 {
			t.Fatal("missing log")
		}
		time.Sleep(10 * time.Millisecond)
	}
	q.Stop = true
	q.RunID = "stale"
	if m.apply(q).RunID != "" || !m.Active() {
		t.Fatal("stale stop")
	}
	q.RunID = "a"
	if !m.apply(q).Exited {
		t.Fatal("did not stop")
	}
	q.Start = true
	q.Stop = false
	if !m.apply(q).Exited {
		t.Fatal("replayed launch")
	}
	q.RunID = "unknown"
	q.Revision++
	q.Stop = true
	q.Start = false
	m.apply(q)
	q.Stop = false
	q.Start = true
	if !m.apply(q).Exited {
		t.Fatal("delayed launch")
	}
}
func TestDirectoryPortAndTail(t *testing.T) {
	sock, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer sock.Close()
	m := New(t.Context(), t.TempDir())
	for i, dir := range []string{"../x", "."} {
		q := link.ManagedRequest{ServiceID: strconv.Itoa(i), Epoch: m.epoch, Start: true, Revision: 1, RunID: "a", Repository: ".", Directory: dir, Command: "sleep 10"}
		if i == 1 {
			q.Port = sock.Addr().(*net.TCPAddr).Port
		}
		if !m.apply(q).Failed {
			t.Fatal("accepted invalid service")
		}
	}
	var b tail
	_, _ = b.Write([]byte(strings.Repeat("a", maxLog+16)))
	if log, next, gap := b.read(0); !gap || next != maxLog+16 || len(log) != maxLog {
		t.Fatal("tail not bounded")
	}
}

func TestExitReason(t *testing.T) {
	m := New(t.Context(), t.TempDir())
	q := link.ManagedRequest{ServiceID: "test", Epoch: m.epoch, Start: true, Revision: 1, RunID: "crash", Repository: ".", Directory: ".", Command: "kill -KILL $$"}
	m.apply(q)
	select {
	case <-m.runs[q.ServiceID].done:
	case <-time.After(5 * time.Second):
		t.Fatal("command did not exit")
	}
	q.Start = false
	if res := m.apply(q); !res.Exited || !res.Failed {
		t.Fatal("unexpected signal must be reported", res)
	}
	q.Start, q.Revision, q.RunID, q.Command = true, 2, "stop", "trap 'exit 143' TERM; echo ready; while true; do sleep 1; done"
	if !m.apply(q).Running {
		t.Fatal("command did not start")
	}
	q.Start, q.Logs = false, true
	deadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(m.apply(q).Log, "ready") {
		if time.Now().After(deadline) {
			t.Fatal("command did not become ready")
		}
		time.Sleep(10 * time.Millisecond)
	}
	q.Stop = true
	if res := m.apply(q); !res.Exited || res.Failed {
		t.Fatal("intentional exit 143", res)
	}
}

func TestTruncatedCredential(t *testing.T) {
	for _, chunks := range [][]string{{"token=", "private\n" + strings.Repeat("a", maxLog-8)}, {"token=private\n" + strings.Repeat("a", maxLog-8)}} {
		var b tail
		for _, chunk := range chunks {
			_, _ = b.Write([]byte(chunk))
		}
		if log, _, gap := b.read(0); !gap || !strings.HasPrefix(log, "*******\na") {
			t.Fatal("truncated secret or missing next line")
		}
	}
}

func TestServiceRunHistoryAndEnvironment(t *testing.T) {
	m := New(t.Context(), t.TempDir())
	q := link.ManagedRequest{ServiceID: "service", Epoch: m.epoch, Repository: ".", Directory: ".", Modes: map[string]string{"NODE_ENV": "production"}}
	start := func(id string, revision uint64) link.ManagedResult {
		t.Helper()
		q.Start, q.Stop, q.Logs, q.LogRunID = true, false, false, ""
		q.RunID, q.Revision = id, revision
		q.Command = "echo " + id + "-$NODE_ENV; echo token=masked"
		r := m.apply(q)
		if !r.SupportsModes || r.RunID != id {
			t.Fatalf("launch: %+v", r)
		}
		q.Start = false
		for range 200 {
			r = m.apply(q)
			if r.Exited {
				return r
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatal("run did not finish")
		return r
	}
	start("one", 1)
	second := start("two", 2)
	if len(second.RecentRuns) != 1 || second.RecentRuns[0].RunID != "one" || second.RecentRuns[0].Version != 1 {
		t.Fatal(second)
	}
	q.Logs, q.LogRunID = true, "one"
	first := m.apply(q)
	if first.RunID != "two" || first.LogRunID != "one" || first.Gap || !strings.Contains(first.Log, "one-production") || strings.Contains(first.Log, "masked") {
		t.Fatalf("bad historical output: %+v", first)
	}
	q.Cursor = first.Next
	if r := m.apply(q); r.Log != "" || r.Gap {
		t.Fatalf("history cursor replayed: %+v", r)
	}
	q.Cursor = 0
	start("three", 3)
	start("four", 4)
	if r := start("five", 5); len(r.RecentRuns) != previousLogLimit || r.RecentRuns[0].RunID != "four" {
		t.Fatal(r)
	}
	q.Logs, q.LogRunID = true, "one"
	if r := m.apply(q); !r.Gap || r.Log != "" {
		t.Fatalf("evicted run unexpectedly returned: %+v", r)
	}
	if r := start("edited", 7); len(r.RecentRuns) != 0 {
		t.Fatalf("history survived a definition edit: %+v", r)
	}
	q.Logs, q.LogRunID = true, "five"
	if r := m.apply(q); !r.Gap || r.Log != "" {
		t.Fatal("log from previous definition exposed", r)
	}
	start("last", 8)
	m.mu.Lock()
	m.runs["service"].dropExpired(time.Now().Add(logRetention + time.Second))
	m.mu.Unlock()
	q.Logs = true
	if r := m.apply(q); !r.Gap || r.Log != "" || len(r.RecentRuns) != 0 || r.RunID != "last" {
		t.Fatalf("expiration must preserve the receipt: %+v", r)
	}
	q.Modes = map[string]string{"SECRET": "value"}
	if r := start("invalid", 9); !r.Failed || r.Running {
		t.Fatal("unsupported mode key", r)
	}
	q.Modes = map[string]string{"NODE_ENV": "not-an-approved-mode"}
	if r := start("invalidmode", 10); !r.Failed || r.Running {
		t.Fatal("unsupported mode value", r)
	}
}
