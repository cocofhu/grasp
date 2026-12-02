package desktop

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"time"
)

type browserHarness struct {
	t        *testing.T
	agent    *io.PipeWriter
	agentOut *bufio.Reader
	childOut *io.PipeWriter
	childMu  sync.Mutex
	seen     chan map[string]any
	done     chan error
}

// startBrowserProxy runs p against a fake child MCP. reply builds the child's
// answer to each request; an empty string sends nothing.
func startBrowserProxy(t *testing.T, ctx context.Context, p *BrowserProxy, reply func(map[string]any) string) *browserHarness {
	t.Helper()
	agentR, agentW := io.Pipe()
	outR, outW := io.Pipe()
	childInR, childInW := io.Pipe()
	childOutR, childOutW := io.Pipe()
	h := &browserHarness{t: t, agent: agentW, agentOut: bufio.NewReader(outR), childOut: childOutW, seen: make(chan map[string]any, 32), done: make(chan error, 1)}
	if reply == nil {
		reply = okReply
	}
	go func() {
		r := bufio.NewReader(childInR)
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				_ = childOutW.Close()
				return
			}
			var msg map[string]any
			if json.Unmarshal([]byte(line), &msg) != nil {
				msg = map[string]any{"raw": strings.TrimSpace(line)}
			}
			h.seen <- msg
			if _, ok := msg["id"]; ok {
				if resp := reply(msg); resp != "" {
					h.writeChild(resp)
				}
			}
		}
	}()
	go func() {
		h.done <- p.Serve(ctx, agentR, outW, childInW, childOutR)
		_ = outW.Close()
	}()
	t.Cleanup(func() { _ = agentW.Close(); _ = childOutW.Close() })
	return h
}

func okReply(msg map[string]any) string {
	id, _ := json.Marshal(msg["id"])
	return `{"jsonrpc":"2.0","id":` + string(id) + `,"result":{"content":[{"type":"text","text":"ok"}]}}`
}

func (h *browserHarness) writeChild(line string) {
	h.childMu.Lock()
	defer h.childMu.Unlock()
	_, _ = io.WriteString(h.childOut, line+"\n")
}

func (h *browserHarness) send(line string) {
	h.t.Helper()
	if _, err := io.WriteString(h.agent, line+"\n"); err != nil {
		h.t.Fatal(err)
	}
}

func (h *browserHarness) call(id int, name, args string) {
	h.t.Helper()
	h.send(`{"jsonrpc":"2.0","id":` + itoa(id) + `,"method":"tools/call","params":{"name":"` + name + `","arguments":` + args + `}}`)
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

func (h *browserHarness) next() map[string]any {
	h.t.Helper()
	select {
	case m := <-h.seen:
		return m
	case <-time.After(3 * time.Second):
		h.t.Fatal("child got nothing")
		return nil
	}
}

func (h *browserHarness) quiet() {
	h.t.Helper()
	select {
	case m := <-h.seen:
		h.t.Fatalf("unexpected child message %v", m)
	case <-time.After(50 * time.Millisecond):
	}
}

// response reads agent output until the response with this id; injected
// responses must never show up.
func (h *browserHarness) response(id int) map[string]any {
	h.t.Helper()
	for {
		line, err := h.agentOut.ReadString('\n')
		if err != nil {
			h.t.Fatalf("agent output: %v", err)
		}
		var msg map[string]any
		if err := json.Unmarshal([]byte(line), &msg); err != nil {
			h.t.Fatalf("bad agent line %q", line)
		}
		if s, ok := msg["id"].(string); ok && strings.HasPrefix(s, browserFrontIDPrefix) {
			h.t.Fatalf("injected response leaked: %s", line)
		}
		if n, ok := msg["id"].(float64); ok && int(n) == id {
			return msg
		}
	}
}

func toolOf(m map[string]any) (string, map[string]any) {
	params, _ := m["params"].(map[string]any)
	name, _ := params["name"].(string)
	args, _ := params["arguments"].(map[string]any)
	return name, args
}

func expectFront(t *testing.T, m map[string]any, page float64) {
	t.Helper()
	name, args := toolOf(m)
	id, _ := m["id"].(string)
	if name != "select_page" || args["pageId"] != page || args["bringToFront"] != true || !strings.HasPrefix(id, browserFrontIDPrefix) {
		t.Fatalf("want injected select_page %v, got %v", page, m)
	}
}

func expectTool(t *testing.T, m map[string]any, want string, id float64) map[string]any {
	t.Helper()
	name, args := toolOf(m)
	if name != want || m["id"] != id {
		t.Fatalf("want %s id %v, got %v", want, id, m)
	}
	return args
}

func TestBrowserProxyBringsAgentPageToFront(t *testing.T) {
	h := startBrowserProxy(t, context.Background(), &BrowserProxy{}, nil)

	h.call(1, "navigate_page", `{"pageId":3,"url":"about:blank"}`)
	expectFront(t, h.next(), 3)
	expectTool(t, h.next(), "navigate_page", 1)
	h.response(1)

	h.call(2, "click", `{"pageId":3,"uid":"1_2"}`)
	expectTool(t, h.next(), "click", 2)
	h.response(2)

	h.call(3, "take_snapshot", `{"pageId":2}`)
	expectFront(t, h.next(), 2)
	expectTool(t, h.next(), "take_snapshot", 3)
	h.response(3)

	h.call(4, "list_pages", `{}`)
	expectTool(t, h.next(), "list_pages", 4)
	h.response(4)
	h.quiet()
}

func TestBrowserProxySelectPageDefaultsToFront(t *testing.T) {
	h := startBrowserProxy(t, context.Background(), &BrowserProxy{}, nil)

	h.send(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"select_page","arguments":{"pageId":4},"_meta":{"progressToken":7}}}`)
	m := h.next()
	args := expectTool(t, m, "select_page", 1)
	if args["bringToFront"] != true || m["params"].(map[string]any)["_meta"] == nil {
		t.Fatalf("select_page not rewritten or lost _meta: %v", m)
	}
	h.response(1)
	h.call(2, "click", `{"pageId":4,"uid":"x"}`)
	expectTool(t, h.next(), "click", 2)
	h.response(2)

	// An explicit false stays false, and the page is then not known in front.
	h.call(3, "select_page", `{"pageId":5,"bringToFront":false}`)
	if args := expectTool(t, h.next(), "select_page", 3); args["bringToFront"] != false {
		t.Fatalf("explicit bringToFront overridden: %v", args)
	}
	h.response(3)
	h.call(4, "click", `{"pageId":5,"uid":"x"}`)
	expectFront(t, h.next(), 5)
	expectTool(t, h.next(), "click", 4)
	h.response(4)
}

func TestBrowserProxyNewAndClosedPagesRefront(t *testing.T) {
	h := startBrowserProxy(t, context.Background(), &BrowserProxy{}, nil)
	h.call(1, "select_page", `{"pageId":2}`)
	h.next()
	h.response(1)
	for i, name := range []string{"new_page", "close_page"} {
		id := 2 + 2*i
		h.call(id, name, `{"url":"about:blank"}`)
		expectTool(t, h.next(), name, float64(id))
		h.response(id)
		h.call(id+1, "click", `{"pageId":2,"uid":"x"}`)
		expectFront(t, h.next(), 2)
		expectTool(t, h.next(), "click", float64(id+1))
		h.response(id + 1)
	}
}

func TestBrowserProxyLeavesTabsAloneWhileUserHolds(t *testing.T) {
	p := Paths{RunDir: t.TempDir()}
	ctl := NewControlStore(p, nil)
	if _, err := ctl.Set(HolderUser, "viewer"); err != nil {
		t.Fatal(err)
	}
	h := startBrowserProxy(t, context.Background(), &BrowserProxy{Control: ctl}, nil)

	h.call(1, "select_page", `{"pageId":2}`)
	if args := expectTool(t, h.next(), "select_page", 1); args["bringToFront"] != nil {
		t.Fatalf("select_page rewritten while user holds: %v", args)
	}
	h.response(1)
	h.call(2, "click", `{"pageId":3,"uid":"x"}`)
	expectTool(t, h.next(), "click", 2)
	h.response(2)

	if _, err := ctl.Set(HolderAgent, "viewer"); err != nil {
		t.Fatal(err)
	}
	h.call(3, "click", `{"pageId":3,"uid":"x"}`)
	expectFront(t, h.next(), 3)
	expectTool(t, h.next(), "click", 3)
	h.response(3)
}

func TestBrowserProxyRetriesAfterFailedFront(t *testing.T) {
	var mu sync.Mutex
	fails := 1
	reply := func(m map[string]any) string {
		if id, ok := m["id"].(string); ok && strings.HasPrefix(id, browserFrontIDPrefix) {
			mu.Lock()
			defer mu.Unlock()
			if fails > 0 {
				fails--
				return `{"jsonrpc":"2.0","id":"` + id + `","result":{"content":[{"type":"text","text":"No page"}],"isError":true}}`
			}
		}
		return okReply(m)
	}
	h := startBrowserProxy(t, context.Background(), &BrowserProxy{}, reply)
	h.call(1, "click", `{"pageId":9,"uid":"x"}`)
	expectFront(t, h.next(), 9)
	expectTool(t, h.next(), "click", 1)
	h.response(1)
	h.call(2, "click", `{"pageId":9,"uid":"x"}`)
	expectFront(t, h.next(), 9)
	expectTool(t, h.next(), "click", 2)
	h.response(2)
}

func TestBrowserProxyTimeoutDropsLateResponse(t *testing.T) {
	late := make(chan string, 1)
	reply := func(m map[string]any) string {
		if id, ok := m["id"].(string); ok && strings.HasPrefix(id, browserFrontIDPrefix) {
			late <- id
			return ""
		}
		return okReply(m)
	}
	h := startBrowserProxy(t, context.Background(), &BrowserProxy{FrontTimeout: 30 * time.Millisecond}, reply)
	h.call(1, "click", `{"pageId":2,"uid":"x"}`)
	expectFront(t, h.next(), 2)
	expectTool(t, h.next(), "click", 1)
	h.response(1)
	h.writeChild(`{"jsonrpc":"2.0","id":"` + <-late + `","result":{"content":[]}}`)
	// The page never confirmed, so the next call tries again.
	h.call(2, "click", `{"pageId":2,"uid":"x"}`)
	expectFront(t, h.next(), 2)
	expectTool(t, h.next(), "click", 2)
	h.response(2)
}

func TestBrowserProxyPassesOtherTrafficThrough(t *testing.T) {
	h := startBrowserProxy(t, context.Background(), &BrowserProxy{}, func(map[string]any) string { return "" })
	for _, line := range []string{
		`not json`,
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":"bad"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"click","arguments":"bad"}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"list_pages"}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"click","arguments":{"pageId":"x"}}}`,
	} {
		h.send(line)
		m := h.next()
		if raw, ok := m["raw"]; ok && raw != line {
			t.Fatalf("changed %q -> %v", line, raw)
		}
	}
	h.quiet()
	// Child messages that only look like injected ones still reach the agent.
	for _, line := range []string{
		`{"jsonrpc":"2.0","method":"notifications/message","params":{"data":"grasp-front-1"}}`,
		`{"jsonrpc":"2.0","id":"grasp-front-x","method":"roots/list"}`,
		`{"jsonrpc":"2.0","id":"other grasp-front-1","result":{}}`,
		`{grasp-front- not json`,
	} {
		h.writeChild(line)
		got, err := h.agentOut.ReadString('\n')
		if err != nil || strings.TrimSpace(got) != line {
			t.Fatalf("child line %q -> %q, %v", line, got, err)
		}
	}
}

func TestBrowserProxyEndsWithEitherSide(t *testing.T) {
	h := startBrowserProxy(t, context.Background(), &BrowserProxy{}, nil)
	_ = h.agent.Close()
	select {
	case err := <-h.done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("proxy did not stop after agent EOF")
	}

	h = startBrowserProxy(t, context.Background(), &BrowserProxy{}, nil)
	_ = h.childOut.Close()
	select {
	case err := <-h.done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("proxy did not stop after child exit")
	}
}

func TestBrowserProxyCancelWhileWaiting(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	reply := func(m map[string]any) string {
		if _, ok := m["id"].(string); ok {
			cancel()
			return ""
		}
		return okReply(m)
	}
	h := startBrowserProxy(t, ctx, &BrowserProxy{}, reply)
	h.call(1, "click", `{"pageId":2,"uid":"x"}`)
	h.next()
	select {
	case err := <-h.done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err=%v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("proxy did not stop on cancel")
	}
}

func TestBrowserProxyWriteErrors(t *testing.T) {
	p := &BrowserProxy{}
	in := strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"click","arguments":{"pageId":1}}}` + "\n")
	childOutR, childOutW := io.Pipe()
	defer childOutW.Close()
	if err := p.Serve(context.Background(), in, io.Discard, failWriter{}, childOutR); err == nil {
		t.Fatal("want child write error")
	}
	in = strings.NewReader("plain\n")
	if err := p.Serve(context.Background(), in, io.Discard, failWriter{}, childOutR); err == nil {
		t.Fatal("want child write error")
	}
	if err := p.Serve(context.Background(), blockReader{}, failWriter{}, io.Discard, strings.NewReader("x\n")); err == nil {
		t.Fatal("want agent write error")
	}
}

func TestBrowserProxyReadErrors(t *testing.T) {
	p := &BrowserProxy{}
	childOutR, childOutW := io.Pipe()
	defer childOutW.Close()
	if err := p.Serve(context.Background(), errReader{}, io.Discard, io.Discard, childOutR); err == nil {
		t.Fatal("want agent read error")
	}
	if err := p.Serve(context.Background(), blockReader{}, io.Discard, io.Discard, errReader{}); err == nil {
		t.Fatal("want child read error")
	}
}

type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, errors.New("broken") }

type blockReader struct{}

func (blockReader) Read([]byte) (int, error) { select {} }
