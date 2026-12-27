package session

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cocofhu/grasp/link"
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	sandboxops "github.com/cocofhu/grasp/plugins/sandbox/manager"
	"github.com/cocofhu/grasp/plugins/storage/blob"
	"github.com/cocofhu/grasp/plugins/usage/api/tokens"
	"github.com/cocofhu/grasp/plugins/usage/api/usageinput"
)

// Exercise the queue with actual Session and Turn streams. Allocation is
// owned by the Gateway test process. There is no provider account or image.
type turnLab struct {
	armed atomic.Bool
	drop  *lostDelivery
	usage usageinput.Reporter
	sandboxops.ProjectRuntime
	base, endpoint, key, binding, work, primary string
	port                                        int
	clients                                     sync.Map
	cut, resume                                 chan struct{}
	starts, observes, confirmations             atomic.Int32
}

func (g *turnLab) client(chat string) *gateway.ACPClient {
	return gateway.NewACPClient("127.0.0.1", g.port).WithPassword(os.Getenv("TEST_TURN_PASSWORD")).WithRuntimeBinding(g.binding).WithChatID(chat).WithSession(g.work, nil)
}

func (g *turnLab) SessionClient(id string) *gateway.ACPClient {
	client, _ := g.clients.Load(id)
	c, _ := client.(*gateway.ACPClient)
	return c
}

func (g *turnLab) BindChat(ctx context.Context, row conversationapi.ChatBinding, _ agentapi.Agent, _ string) (map[string]string, error) {
	c := g.client(row.ChatID)
	name := "neighbor"
	if g.drop != nil {
		name = "delivery"
	} else if row.ID == g.primary {
		name = "primary"
	}
	spec, err := json.Marshal(map[string]any{"cwd": g.work, "env": map[string]string{"AGENT_PROVIDER": "codex", "TEST_CASE": name}})
	if err != nil {
		return nil, err
	}
	if err := c.BindChat(ctx, spec); err != nil {
		return nil, err
	}
	if err := c.Connect(ctx); err != nil {
		return nil, err
	}
	g.clients.Store(row.ID, c)
	return nil, nil
}

func (g *turnLab) dial(ctx context.Context, op string) (net.Conn, error) {
	return link.DialTurn(ctx, &http.Transport{DialContext: (&net.Dialer{}).DialContext}, g.endpoint, g.key, g.binding, op)
}

func (g *turnLab) RunChat(ctx context.Context, row conversationapi.ChatBinding, text string, images []blob.PromptImage, _ *messageapi.ChatExecution, on func(json.RawMessage)) (*tokens.TokenUsage, tokens.TokenUsageByModel, error) {
	c := g.SessionClient(row.ID)
	c.WithTurnDialer(func(ctx context.Context, op string) (net.Conn, error) {
		conn, err := g.dial(ctx, op)
		if g.drop != nil && err == nil {
			g.starts.Add(1)
			return &dropControls{Conn: conn, drop: g.drop}, nil
		}
		if row.ID != g.primary || err != nil {
			return conn, err
		}
		g.starts.Add(1)
		return &cutFrame{Conn: conn, lab: g}, nil
	})
	result, err := c.StartTurn(ctx, text, images, on)
	if result == nil {
		c.Close()
		return nil, nil, err
	}
	if g.usage != nil {
		g.usage.Report(ctx, usageinput.Report{ID: result.OpID, At: result.EndedAt, SessionID: row.ID, SandboxID: row.SandboxID,
			Source: tokens.TokenLedgerSourceConversation, Phase: tokens.TokenLedgerPhaseChat, Status: result.UsageStatus(err),
			Usage: result.Usage, ByModel: result.UsageByModel})
	}
	return result.Usage, result.UsageByModel, err
}

func (g *turnLab) ResumeTurn(ctx context.Context, row conversationapi.ChatBinding, _ agentapi.Agent, id string, _ *messageapi.ChatExecution, on func(json.RawMessage)) (*usageinput.Report, error) {
	g.observes.Add(1)
	c := g.client(row.ChatID).WithTurnDialer(g.dial)
	g.clients.Store(row.ID, c)
	_, err := c.ResumeTurn(ctx, id, on)
	return nil, err
}

func (g *turnLab) ConfirmTurn(ctx context.Context, row conversationapi.ChatBinding, _ agentapi.Agent, reply string, position int) error {
	if g.drop != nil {
		g.drop.armed.Store(true)
	}
	c := g.SessionClient(row.ID)
	if c == nil || !c.IsConnected() {
		c = g.client(row.ChatID).WithTurnDialer(g.dial)
	}
	defer c.Close()
	err := c.ConfirmTurn(ctx, reply, position)
	if err == nil {
		g.confirmations.Add(1)
	}
	return err
}

// Deliver just the first byte of the first repeated character in its actual
// WebSocket frame. The reader receives EOF only after A has lost the Runner.
type cutFrame struct {
	net.Conn
	lab    *turnLab
	broken bool
}

func (c *cutFrame) Read(p []byte) (int, error) {
	if c.broken {
		<-c.lab.resume
		return 0, io.ErrUnexpectedEOF
	}
	n, err := c.Conn.Read(p)
	if i := bytes.IndexByte(p[:n], sameChunk[0]); i >= 0 && c.lab.armed.Load() {
		c.broken = true
		close(c.lab.cut)
		return i + 1, nil
	}
	return n, err
}

func (g *turnLab) sessionRelay(t *testing.T) {
	t.Helper()
	u, err := url.Parse("http://runner")
	if err != nil {
		t.Fatal(err)
	}
	proxy := httputil.NewSingleHostReverseProxy(u)
	proxy.Transport = &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return link.DialService(ctx, &http.Transport{DialContext: (&net.Dialer{}).DialContext}, g.endpoint, g.key, g.binding, link.Target{Service: link.Session})
	}}
	srv := httptest.NewServer(proxy)
	t.Cleanup(srv.Close)
	g.port = srv.Listener.Addr().(*net.TCPAddr).Port
}

func (g *turnLab) handoff(t *testing.T) {
	t.Helper()
	client := http.Client{Timeout: 10 * time.Second}
	status := func(method, path string) int {
		req, err := http.NewRequestWithContext(t.Context(), method, g.base+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		return res.StatusCode
	}
	if status("POST", "/handoff") != 204 {
		t.Fatal("could not drain A")
	}
	sandboxtest.WaitForWithin(t, "B owns Runner", 20*time.Second, func() bool { return status("GET", "/online") == 200 })
}

func newTurnLab(t *testing.T) *turnLab {
	t.Helper()
	base := os.Getenv("TEST_TURN_GATEWAY")
	if base == "" {
		t.Skip("started by the turn handoff tests in the Gateway module")
	}
	return &turnLab{base: base, endpoint: base + "/api/v1/sandboxes/" + os.Getenv("TEST_TURN_INSTANCE") + link.StreamSuffix,
		key: os.Getenv("TEST_TURN_SECRET"), binding: os.Getenv("TEST_TURN_BINDING"), work: os.Getenv("TEST_TURN_WORK"),
		cut: make(chan struct{}), resume: make(chan struct{})}
}

func TestTurnStreamThroughGateways(t *testing.T) {
	g := newTurnLab(t)
	resume := sync.OnceFunc(func() { close(g.resume) })
	defer resume()
	installStreamTool(t, g.work)
	g.sessionRelay(t)
	s, peer := streamReplica(t, 0)
	project := testProject(t, s, nil)
	x, y := streamChatRow(t, s, project), streamChatRow(t, s, project)
	if x.SandboxID != y.SandboxID || x.ChatID == y.ChatID {
		t.Fatal("expected adjacent workers")
	}
	g.ProjectRuntime, g.primary = s.env, x.ID
	s.env = g
	live, head := streamSubscribe(t, s, x, -1, "")
	neighbor, _ := streamSubscribe(t, s, y, -1, "")
	a := deltaTrace{turn: streamStart(t, s, x, "primary")}
	a.read(t, live, firstChunk)
	b := deltaTrace{turn: streamStart(t, s, y, "neighbor")}
	b.read(t, neighbor, "")
	assertStreamReply(t, s, y, b, []string{"neighbor"})
	tail := deltaTrace{turn: a.turn, seq: a.seq, position: a.position}
	suffix, snap := streamSubscribe(t, peer, x, a.seq, head.Payload["streamId"].(string))
	if snap.Payload["turnSeq"] != a.position {
		t.Fatalf("wrong peer prefix %+v", snap)
	}
	g.armed.Store(true)
	if err := os.WriteFile(filepath.Join(g.work, "release"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	select {
	case <-g.cut:
	case <-time.After(10 * time.Second):
		t.Fatal("no partial frame")
	}
	g.handoff(t)
	resume()
	a.read(t, live, "")
	tail.read(t, suffix, "")
	assertStreamReply(t, s, x, a, []string{firstChunk, sameChunk, sameChunk, lastChunk})
	if a.position != tail.position || a.tools != 1 || strings.Join(tail.text, "") != sameChunk+sameChunk+lastChunk || g.starts.Load() != 1 || g.observes.Load() != 1 {
		t.Fatalf("live=%+v tail=%+v start=%d observe=%d", a, tail, g.starts.Load(), g.observes.Load())
	}
	for _, name := range []string{"primary", "neighbor"} {
		raw, err := os.ReadFile(filepath.Join(g.work, name))
		if err != nil || string(raw) != "prompt\nmodel\ntool\n" {
			t.Fatalf("%s: effects %q, %v", name, raw, err)
		}
		t.Logf("%s prompt=1 model=1 tool=1", name)
	}
}
