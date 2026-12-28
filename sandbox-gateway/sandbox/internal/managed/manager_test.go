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
