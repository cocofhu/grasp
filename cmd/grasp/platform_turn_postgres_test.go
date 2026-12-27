//go:build linux

package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/jackc/pgx/v5"

	"github.com/cocofhu/grasp/cmd/grasp/config"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/databasetest/objecttest"
	"github.com/cocofhu/grasp/link"
	opsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	"github.com/cocofhu/grasp/plugins/identity/accounts/authtest"
	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
	projectapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/worktree"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	"github.com/cocofhu/grasp/plugins/sandbox/manager/resident"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
	settings "github.com/cocofhu/grasp/plugins/storage/settings"
)

// Each subprocess runs the compiled installation with its own HTTP listener,
// database pool, Redis subscriber, queue and MCP Host. Only the guest and the
// object bucket are simulated. No provider process or external service is used.
type platformNodeConfig struct {
	DSN, Bucket, Gateway, Redis string
	Seed                        bool
}

type platformResident struct{ *resident.Service }

func (*platformResident) Wake(context.Context, uint) error { return nil }

func servePlatformNode(t *testing.T) {
	var in platformNodeConfig
	if json.NewDecoder(os.Stdin).Decode(&in) != nil {
		t.Fatal("missing fixture")
	}
	file := os.NewFile(3, "listener")
	ln, err := net.FileListener(file)
	_ = file.Close()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("GRASP_REDIS_URL", "redis://"+in.Redis)
	t.Setenv("GRASP_SECRETS_KEY", base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{42}, 32)))
	cfg := &config.Config{}
	cfg.Database = settings.DatabaseConfig{Driver: settings.DatabaseDriverPostgres, DSN: in.DSN}
	cfg.Storage.S3 = databasetest.S3Config(in.Bucket)
	cfg.Sandbox.SSHKeyPath = objecttest.SSHKey(t)
	cfg.Server.MCPAdvertise = "http://" + ln.Addr().String()
	core := openPreviewInstallation(t, cfg)
	r := &platformResident{core.Sandbox.OpenResidents(sandboxtest.Client(in.Gateway, ""), sandboxtest.InstallationID)}
	ws := core.Projects.Service.Open(func(context.Context, string, string, []reporef.SessionRepo) (worktree.Client, func(), error) {
		return emptyCheckout{}, func() {}, nil
	})
	t.Cleanup(ws.Stop)
	sessions, err := core.AgentLoop.Project.Open(ws, r)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sessions.StopQueueEdits)
	var ids []string
	if in.Seed {
		db := core.Storage.DB
		authtest.SeedAccount(t, db, "alice", "fixture", false)
		seedHandoffAgents(t, core)
		agent, ok := core.Agent.Catalog.Get("author")
		if !ok {
			t.Fatal("no fixture agent")
		}
		agent.Capabilities.Tools = []string{"get_history"}
		if err := core.Agent.Catalog.Save(agent); err != nil {
			t.Fatal(err)
		}
		project, err := ws.CreateProject(t.Context(), "alice", projectapi.ProjectInput{Name: "fixture", RequestID: "5dd5a90e-9a49-4aee-9d38-fc97d4f165b3"})
		if err != nil {
			t.Fatal(err)
		}
		sb := sandboxschema.Sandbox{Name: sandboxtest.LocalID("platform"), Token: "fixture", ProjectID: project.ID, ProjectOwner: "alice", Status: sandboxstate.SandboxStatusRunning}
		if err := db.Create(&sb).Error; err != nil {
			t.Fatal(err)
		}
		for _, key := range []string{"one", "two"} {
			v, err := sessions.Create(t.Context(), "alice", opsapi.CreateInput{ProjectID: project.ID, RequestID: key, AgentName: "author"})
			if err != nil {
				t.Fatal(err)
			}
			ids = append(ids, v.ID)
		}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /ready", func(w http.ResponseWriter, r *http.Request) { _ = json.NewEncoder(w).Encode(ids) })
	mux.HandleFunc("POST /submit/{id}/{text}", func(w http.ResponseWriter, r *http.Request) {
		text := r.PathValue("text")
		receipt, err := sessions.QueueTurn(r.PathValue("id"), "alice", opsapi.TurnInput{ClientMessageID: text, Text: text})
		if err != nil {
			http.Error(w, err.Error(), 409)
			return
		}
		_, _ = io.WriteString(w, receipt.UserMsgID)
	})
	mux.HandleFunc("POST /cancel/{id}", func(w http.ResponseWriter, r *http.Request) {
		if err := sessions.Cancel(r.PathValue("id"), "alice"); err != nil {
			http.Error(w, err.Error(), 409)
		}
	})
	mux.HandleFunc("POST /recover", func(w http.ResponseWriter, r *http.Request) { sessions.RecoverSessions(t.Context()) })
	mux.HandleFunc("GET /messages/{id}", func(w http.ResponseWriter, r *http.Request) {
		rows, err := sessions.Messages(r.PathValue("id"), "alice")
		if err != nil {
			w.WriteHeader(500)
			return
		}
		_ = json.NewEncoder(w).Encode(rows)
	})
	mux.HandleFunc("/mcp/sessions/{id}", func(w http.ResponseWriter, r *http.Request) {
		core.Mcp.Host.ServeSessionHTTP(w, r, r.PathValue("id"), strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
	})
	server := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() { _, _ = io.Copy(io.Discard, os.Stdin); _ = server.Close() }()
	if err := server.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
		t.Fatal(err)
	}
}

type nodeProcess struct {
	url    string
	cmd    *exec.Cmd
	log    bytes.Buffer
	finish func()
}

func startPlatformNode(t *testing.T, in platformNodeConfig) *nodeProcess {
	t.Helper()
	listener, err := net.ListenTCP("tcp", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	f, err := listener.File()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	node := &nodeProcess{url: "http://" + listener.Addr().String()}
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestPlatformTurnServers$", "-test.timeout=4m")
	node.cmd = cmd
	cmd.ExtraFiles = []*os.File{f}
	cmd.Env = []string{"GRASP_TEST_PLATFORM_NODE=1", "PATH=/usr/local/bin:/usr/bin:/bin", "HOME=" + t.TempDir(), "TMPDIR=" + t.TempDir(), "GOMAXPROCS=2"}
	cmd.Stdout, cmd.Stderr = &node.log, &node.log
	pipe, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait(); close(done) }()
	node.finish = sync.OnceFunc(func() {
		_ = pipe.Close()
		select {
		case <-done:
		case <-time.After(8 * time.Second):
			_ = cmd.Process.Kill()
			<-done
		}
	})
	t.Cleanup(node.finish)
	if err := json.NewEncoder(pipe).Encode(in); err != nil {
		t.Fatal(err)
	}
	sandboxtest.WaitForWithin(t, "Server listener", 45*time.Second, func() bool {
		select {
		case err := <-done:
			t.Fatalf("replica exited before serving: %v", err)
		default:
		}
		client := http.Client{Timeout: 200 * time.Millisecond}
		resp, err := client.Get(node.url + "/ready")
		if err != nil {
			return false
		}
		_ = resp.Body.Close()
		return resp.StatusCode == 200
	})
	return node
}

func (n *nodeProcess) request(t *testing.T, method, path, bearer, body string, want int) string {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, n.url+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	client := http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal("local Server request failed")
	}
	defer func() { _ = resp.Body.Close() }()
	out, err := io.ReadAll(resp.Body)
	if err != nil || bearer != "" && bytes.Contains(out, []byte(bearer)) {
		t.Fatal("invalid or unredacted response")
	}
	if resp.StatusCode != want {
		t.Fatalf("local %s returned %d, want %d", path, resp.StatusCode, want)
	}
	return string(out)
}

type runnerStart struct {
	op, token, worker string
	complete          chan struct{}
}

func (runnerStart) String() string   { return "[redacted]" }
func (runnerStart) GoString() string { return "[redacted]" }

func platformGuest(t *testing.T) (string, <-chan runnerStart, <-chan runnerStart) {
	t.Helper()
	starts := make(chan runnerStart, 8)
	observes := make(chan runnerStart, 8)
	origin, _ := sandboxtest.ACPServer(t)
	t.Cleanup(origin.Close)
	bridge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		if path != link.TurnStartPath && path != link.TurnObservePath {
			if r.Header.Get("X-Grasp-Platform-Authorization") != "" {
				t.Error("bearer on preparation")
			}
			origin.Config.Handler.ServeHTTP(w, r)
			return
		}
		ws := websocket.Upgrader{}
		c, err := ws.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = c.Close() }()
		op := r.URL.Query().Get("operation")
		auth := r.Header.Get("X-Grasp-Platform-Authorization")
		item := runnerStart{op: op, worker: r.Header.Get("X-Grasp-Generation"), complete: make(chan struct{})}
		if path == link.TurnStartPath {
			if !item.receive(t, r, c) {
				return
			}
		} else if auth != "" {
			t.Error("bearer repeated on observation")
			return
		}
		if c.WriteJSON(sandboxtest.TurnSnapshot(r, nil)) != nil {
			return
		}
		if path == link.TurnStartPath {
			starts <- item
		} else {
			observes <- item
		}
		item.reply(t.Context(), c)
	}))
	t.Cleanup(bridge.Close)
	fg := sandboxtest.New(t)
	fg.RuntimeBinding = "fixture-generation"
	fg.SeedSession(sandboxtest.LocalID("platform"), bridge.Listener.Addr().String())
	return fg.Server.URL, starts, observes
}

func TestPlatformTurnServers(t *testing.T) {
	if os.Getenv("GRASP_TEST_PLATFORM_NODE") == "1" {
		servePlatformNode(t)
		return
	}
	redis := os.Getenv("TEST_REDIS_ADDR")
	if redis == "" {
		t.Skip("requires TEST_REDIS_ADDR and TEST_POSTGRES_DSN")
	}
	if host, _, err := net.SplitHostPort(redis); err != nil || !net.ParseIP(host).IsLoopback() {
		t.Fatal("use an isolated loopback Redis")
	}
	dsn := databasetest.PostgresDSN(t)
	guest, starts, observes := platformGuest(t)
	in := platformNodeConfig{DSN: dsn, Bucket: databasetest.S3Server(t).Endpoint, Gateway: guest, Redis: redis, Seed: true}
	a := startPlatformNode(t, in)
	var ids []string
	if json.Unmarshal([]byte(a.request(t, "GET", "/ready", "", "", 200)), &ids) != nil || len(ids) != 2 {
		t.Fatal("missing fixture conversations")
	}
	in.Seed = false
	b := startPlatformNode(t, in)
	conn, err := pgx.Connect(t.Context(), dsn)
	if err != nil {
		t.Fatal("local PostgreSQL unavailable")
	}
	defer func() { _ = conn.Close(context.Background()) }()
	first := submitTurn(t, starts, a, ids[0], "first")
	checkHistory(t, b, ids[0], first, true)
	checkHistory(t, b, ids[1], first, false)
	sibling := submitTurn(t, starts, b, ids[1], "sibling")
	checkHistory(t, a, ids[1], sibling, true)
	checkHistory(t, a, ids[0], sibling, false)
	close(sibling.complete)
	waitSettled(t, conn, ids[1])
	checkHistory(t, a, ids[1], sibling, false)
	checkLongPlatformTurn(t, conn, ids[0], first)
	checkHistory(t, b, ids[0], first, true)
	if err := a.cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	a.finish()
	sandboxtest.WaitForWithin(t, "old lease expiry", 23*time.Second, func() bool {
		var expired bool
		err := conn.QueryRow(t.Context(), "SELECT expires_at <= extract(epoch from clock_timestamp()) * 1000 FROM chat_executions WHERE session_id=$1", ids[0]).Scan(&expired)
		return err == nil && expired
	})
	checkHistory(t, b, ids[0], first, false)
	b.request(t, "POST", "/recover", "", "", 200)
	select {
	case observed := <-observes:
		if observed.op != first.op || observed.worker != first.worker {
			t.Fatal("adopted wrong operation or Worker")
		}
		checkHistory(t, b, ids[0], first, true)
		close(observed.complete)
	case <-starts:
		t.Fatal("takeover submitted another prompt")
	case <-time.After(15 * time.Second):
		t.Fatal("no observation after takeover")
	}
	waitSettled(t, conn, ids[0])
	checkHistory(t, b, ids[0], first, false)
	transcript := b.request(t, "GET", "/messages/"+ids[0], "", "", 200)
	if !strings.Contains(transcript, "local reply") || strings.Contains(transcript, first.token) {
		t.Fatal("missing completed reply")
	}
	next := submitTurn(t, starts, b, ids[0], "second")
	if next.token == first.token || next.worker != first.worker {
		t.Fatal("incorrect grant lifetime on Worker reuse")
	}
	checkHistory(t, b, ids[0], first, false)
	checkHistory(t, b, ids[0], next, true)
	b.request(t, "POST", "/cancel/"+ids[0], "", "", 200)
	checkHistory(t, b, ids[0], next, false)
	waitSettled(t, conn, ids[0])
	b.finish()
	for _, item := range []runnerStart{first, sibling, next} {
		if strings.Contains(a.log.String(), item.token) || strings.Contains(b.log.String(), item.token) {
			t.Fatal("bearer leaked into Server logs")
		}
	}
}

func checkLongPlatformTurn(t *testing.T, conn *pgx.Conn, id string, item runnerStart) {
	t.Helper()
	// Move the deadline close to expiry, then require the real lease heartbeat
	// to carry it past the original cutoff without minting or dispatching again.
	var shortened int64
	err := conn.QueryRow(t.Context(), "UPDATE chat_executions SET platform_expires_at=(extract(epoch from clock_timestamp())*1000)::bigint+12000 WHERE session_id=$1 RETURNING platform_expires_at", id).Scan(&shortened)
	if err != nil {
		t.Fatal("missing original operation")
	}
	sandboxtest.WaitForWithin(t, "long turn renewal", 11*time.Second, func() bool {
		var deadline int64
		var row string
		err := conn.QueryRow(t.Context(), "SELECT platform_expires_at, row_to_json(e)::text FROM chat_executions e WHERE session_id=$1", id).Scan(&deadline, &row)
		if strings.Contains(row, item.token) {
			t.Fatal("plaintext in execution")
		}
		return err == nil && deadline > shortened+60000
	})
}

func submitTurn(t *testing.T, starts <-chan runnerStart, n *nodeProcess, id, text string) runnerStart {
	t.Helper()
	turn := n.request(t, "POST", "/submit/"+id+"/"+text, "", "", 200)
	select {
	case observed := <-starts:
		if observed.op != gateway.TurnOperation(turn) {
			t.Fatal("wrong operation")
		}
		return observed
	case <-time.After(20 * time.Second):
		t.Fatal("Worker did not receive the submitted turn")
	}
	return runnerStart{}
}

func checkHistory(t *testing.T, n *nodeProcess, id string, item runnerStart, allowed bool) {
	t.Helper()
	want := 401
	if allowed {
		want = 200
	}
	response := n.request(t, "POST", "/mcp/sessions/"+id, item.token, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"get_history","arguments":{}}}`, want)
	if allowed && (!strings.Contains(response, id) || strings.Contains(response, `"isError":true`)) {
		t.Fatal("history tool failed")
	}
}

func waitSettled(t *testing.T, conn *pgx.Conn, id string) {
	t.Helper()
	sandboxtest.WaitForWithin(t, "settled transcript and cleared execution", 15*time.Second, func() bool {
		var done bool
		err := conn.QueryRow(t.Context(), "SELECT claim IS NULL AND platform_binding IS NULL AND platform_digest IS NULL AND platform_expires_at=0 FROM chat_executions WHERE session_id=$1", id).Scan(&done)
		return err == nil && done
	})
}

// Only the Runner side observes the private HTTP upgrade headers.
func (item *runnerStart) receive(t *testing.T, r *http.Request, c *websocket.Conn) bool {
	t.Helper()
	_, msg, err := c.ReadMessage()
	if err != nil {
		return false
	}
	item.token = strings.TrimPrefix(r.Header.Get("X-Grasp-Platform-Authorization"), "Bearer ")
	var prompt struct{ Op, OpID, Text string }
	if !strings.HasPrefix(r.Header.Get("X-Grasp-Platform-Authorization"), "Bearer ") || item.token == "" || r.Header.Get("X-Grasp-Platform-Endpoint") == "" || item.worker == "" ||
		bytes.Contains(msg, []byte(item.token)) || strings.Contains(r.RequestURI, item.token) || json.Unmarshal(msg, &prompt) != nil || prompt.Op != link.TurnStart || prompt.OpID != item.op || prompt.Text == "" {
		t.Error("invalid start or credential in prompt/URL")
		return false
	}

	return true
}

func (item runnerStart) reply(ctx context.Context, c *websocket.Conn) {
	op := item.op
	cancel := make(chan string, 1)
	go func() {
		var msg struct{ Op, OpID string }
		if c.ReadJSON(&msg) == nil && msg.Op == "cancel" && msg.OpID == op {
			cancel <- "cancelled"
		} else {
			cancel <- ""
		}
	}()
	stop := "end_turn"
	select {
	case <-item.complete:
	case stop = <-cancel:
		if stop == "" {
			return
		}
	case <-ctx.Done():
		return
	}
	reply := map[string]any{"type": "session_update", "update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "local reply"}}}
	for _, body := range []map[string]any{reply, {"type": "prompt_done", "stopReason": stop}} {
		if c.WriteJSON(map[string]any{"op": "event", "opId": op, "data": body}) != nil {
			return
		}
	}
}
