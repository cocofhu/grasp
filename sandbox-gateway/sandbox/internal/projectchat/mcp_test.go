package projectchat

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cocofhu/grasp/link"
)

const historyCall = `{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"get_history","arguments":{}}}`

func historyCatalog(t *testing.T) *toolCatalog {
	t.Helper()
	tools, err := parseCatalog(json.RawMessage(`[{"name":"get_history","inputSchema":{"type":"object"}}]`))
	if err != nil {
		t.Fatal(err)
	}
	return tools
}

func prepareAccess(t *testing.T, s *platformSlot, endpoint string, epoch int64) *http.Request {
	t.Helper()
	op := link.TurnOperation(fmt.Sprint(epoch))
	req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("%s?chat=test&operation=%s&epoch=%d", link.TurnStartPath, op, epoch), nil)
	req.Header.Set(generationHeader, "worker")
	req.Header.Set(platformEndpoint, endpoint)
	req.Header.Set(platformAuthorization, fmt.Sprintf("Bearer synthetic-scope-%d", epoch))
	req = ReceivePlatform(req)
	if req == nil || !s.bind(req) || s.begin("unrelated", false) != nil || s.pin() != nil || s.begin(op, false) == nil || s.begin(op, false) != nil {
		t.Fatal("unexpected operation admission")
	}
	return req
}

type splitFrame struct {
	io.Reader
	io.Writer
}

// The second read begins after serveMCP has received the first fragment.
// Reuse that very same connection and ID for the next turn.
func TestPlatformSplitFrameDoesNotBorrowNextGrant(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("Authorization") != "Bearer synthetic-scope-2" {
			t.Error("unexpected grant")
		}
		_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":7,"result":{"content":[]}}`)
	}))
	defer srv.Close()
	var s platformSlot
	old := prepareAccess(t, &s, srv.URL, 1)
	one := s.pin()
	if strings.Contains(fmt.Sprintf("%v %#v", one, one), "synthetic-scope") {
		t.Fatal("credential in diagnostic formatting")
	}
	read, write := net.Pipe()
	defer func() { _ = read.Close(); _ = write.Close() }()
	_ = write.SetDeadline(time.Now().Add(5 * time.Second))
	tools := historyCatalog(t)
	ready := make(chan struct{})
	go func() {
		serveMCP(t.Context(), splitFrame{Reader: io.MultiReader(strings.NewReader(historyCall[:12]), signalReader{Reader: read, ready: ready}), Writer: read}, tools, s.pin)
	}()
	select {
	case <-ready:
	case <-time.After(5 * time.Second):
		t.Fatal("partial request missing")
	}
	next := prepareAccess(t, &s, srv.URL, 2)
	two := s.pin()
	s.end(one)
	if s.pin() != two || one.ctx.Err() == nil || s.bind(old) {
		t.Fatal("a late close changed the new operation")
	}
	do := func(line string, success bool) {
		t.Helper()
		if _, err := io.WriteString(write, line+"\n"); err != nil {
			t.Fatal(err)
		}
		var response mcpResponse
		if json.NewDecoder(write).Decode(&response) != nil || string(response.ID) != "7" || (response.Result != nil) != success || (response.Error != nil) == success {
			t.Fatal("unexpected MCP response")
		}
	}
	do(historyCall[12:], false)
	do(historyCall, true)
	s.end(two)
	if s.bind(next) || s.pin() != nil || s.current.authorization != "" || s.current.endpoint != "" {
		t.Fatal("ended operation retained a credential")
	}
	do(historyCall, false)
	if calls.Load() != 1 {
		t.Fatal("unexpected platform request count")
	}
}

type signalReader struct {
	io.Reader
	ready chan struct{}
}

func (r signalReader) Read(b []byte) (int, error) {
	select {
	case <-r.ready:
	default:
		close(r.ready)
	}
	return r.Reader.Read(b)
}

func TestPlatformStdioNoCredentialOrRedirect(t *testing.T) {
	for _, mode := range []string{"rejected", "redirect", "reflected", "wrong-id", "error"} {
		t.Run(mode, func(t *testing.T) {
			var calls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				w.Header().Set("X-Debug", r.Header.Get("Authorization"))
				switch mode {
				case "rejected":
					http.Error(w, r.Header.Get("Authorization"), http.StatusUnauthorized)
				case "redirect":
					http.Redirect(w, r, "/never", http.StatusTemporaryRedirect)
				case "reflected":
					_, _ = fmt.Fprintf(w, `{"jsonrpc":"2.0","id":7,"result":{"text":%q}}`, r.Header.Get("Authorization"))
				case "wrong-id":
					_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":99,"result":{"text":"foreign result"}}`)
				case "error":
					_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":7,"error":{"message":"private detail"}}`)
				}
			}))
			defer srv.Close()
			var s platformSlot
			prepareAccess(t, &s, srv.URL, 1)
			defer s.clear()
			var out bytes.Buffer
			serveMCP(context.Background(), splitFrame{strings.NewReader(historyCall + "\n"), &out}, historyCatalog(t), s.pin)
			if calls.Load() != 1 || !strings.Contains(out.String(), "tool unavailable") || strings.Contains(out.String(), "synthetic-scope") || strings.Contains(out.String(), "private detail") || strings.Contains(out.String(), "foreign result") {
				t.Fatal("failed to contain platform response")
			}
		})
	}
}
