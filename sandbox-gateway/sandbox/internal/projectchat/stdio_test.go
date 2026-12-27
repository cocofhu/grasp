package projectchat

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"sync/atomic"
	"testing"
	"time"
)

// Use a real descendant with the same executable and kernel peer credentials.
// Its parent plays both Worker and supervisor in this transport test.
func TestStdioPeer(t *testing.T) {
	if os.Getenv("GRASP_TEST_STDIO_PEER") == "" {
		return
	}
	c, err := net.DialUnix("unix", nil, workerAddress(os.Getppid()))
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		_, _ = io.Copy(c, os.Stdin)
		_ = c.CloseWrite()
	}()
	_, _ = io.Copy(os.Stdout, c)
	_ = c.Close()
}

func openPeer(t *testing.T) func(string) mcpResponse {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestStdioPeer$")
	cmd.Env = []string{"GRASP_TEST_STDIO_PEER=1"}
	in, err := cmd.StdinPipe()
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	if err = cmd.Start(); err != nil {
		cancel()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cancel()
		_ = cmd.Wait()
	})
	reader := bufio.NewReader(out)
	return func(line string) mcpResponse {
		t.Helper()
		if _, err := io.WriteString(in, line+"\n"); err != nil {
			t.Fatal(err)
		}
		data, err := reader.ReadBytes('\n')
		var reply mcpResponse
		if err != nil || json.Unmarshal(data, &reply) != nil || string(reply.ID) != "7" {
			t.Fatalf("expected a reply with the original ID: %v", err)
		}
		return reply
	}
}

func TestPlatformLateFirstCall(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("Authorization") != "Bearer synthetic-scope-2" {
			t.Error("wrong operation")
		}
		_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":7,"result":{"content":[]}}`)
	}))
	defer srv.Close()
	var s platformSlot
	stop, err := s.listen(os.Getpid(), historyCatalog(t))
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	defer s.clear()

	// Only discovery has arrived. Not even the first byte of the call
	// reaches the socket until the next operation is active.
	old := openPeer(t)
	if old(`{"jsonrpc":"2.0","id":7,"method":"tools/list"}`).Result == nil {
		t.Fatal("missing local discovery")
	}
	prepareAccess(t, &s, srv.URL, 1)
	s.end(s.pin())
	grant := prepareAccess(t, &s, srv.URL, 2)
	if reply := old(historyCall); reply.Error == nil || reply.Result != nil || calls.Load() != 0 {
		t.Fatal("old stdio borrowed the next grant")
	}
	if reply := openPeer(t)(historyCall); reply.Error != nil || reply.Result == nil || calls.Load() != 1 {
		t.Fatal("new stdio lost its own grant")
	}
	s.clear()
	if s.bind(grant) || s.pin() != nil {
		t.Fatal("closed Worker accepted a stale start")
	}
}
