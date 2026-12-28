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
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/cocofhu/grasp/cmd/grasp/config"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/databasetest/objecttest"
	opsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	"github.com/cocofhu/grasp/plugins/agent/api/grants"
	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/worktree"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	settings "github.com/cocofhu/grasp/plugins/storage/settings"
)

// Each subprocess runs the compiled installation with its own HTTP listener,
// database pool, Redis subscriber, queue and MCP Host. Only the guest and the
// object bucket are simulated. No provider process or external service is used.
type platformNodeConfig struct {
	DSN, Bucket, Gateway, Redis string
	Seed, SideChat              bool
}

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
		tools := []string{"get_history"}
		if in.SideChat {
			tools = append(tools, grants.ToolSendMessage)
		}
		ids = seedPlatformChats(t, core, &projectServices{service: ws, sessions: sessions}, tools, "one", "two")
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
	mux.HandleFunc("POST /cancel/{id}/{turn}/{control}", func(w http.ResponseWriter, r *http.Request) {
		if _, err := sessions.Cancel(r.Context(), r.PathValue("id"), "alice", opsapi.CancelInput{TurnID: r.PathValue("turn"), ControlID: r.PathValue("control")}); err != nil {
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

func platformRedis(t *testing.T) string {
	t.Helper()
	redis := os.Getenv("TEST_REDIS_ADDR")
	if redis == "" {
		t.Skip("requires TEST_REDIS_ADDR and TEST_POSTGRES_DSN")
	}
	if host, _, err := net.SplitHostPort(redis); err != nil || !net.ParseIP(host).IsLoopback() {
		t.Fatal("use an isolated loopback Redis")
	}
	return redis
}

// Exercise two independently dispatched, simultaneously active turns. Same
// fixture user, project, sandbox and shared services, separate PG schemas.
// A denial at an idle node would not exercise the second live grant.
func TestPlatformTurnEntries(t *testing.T) {
	redis := platformRedis(t)
	bucket := databasetest.S3Server(t).Endpoint
	type entry struct {
		node        *nodeProcess
		id, sibling string
		starts      <-chan runnerStart
		turn        runnerStart
		conn        *pgx.Conn
	}
	var entries [2]entry
	for i := range entries {
		dsn := databasetest.PostgresDSN(t)
		guest, starts, _ := platformGuest(t)
		node := startPlatformNode(t, platformNodeConfig{DSN: dsn, Bucket: bucket, Gateway: guest, Redis: redis, Seed: true, SideChat: true})
		var ids []string
		if json.Unmarshal([]byte(node.request(t, "GET", "/ready", "", "", 200)), &ids) != nil || len(ids) != 2 {
			t.Fatal("missing local chats")
		}
		conn, err := pgx.Connect(t.Context(), dsn)
		if err != nil {
			t.Fatal("local PostgreSQL unavailable")
		}
		t.Cleanup(func() { _ = conn.Close(context.Background()) })
		entries[i] = entry{node, ids[0], ids[1], starts, submitTurn(t, starts, node, ids[0], "first"), conn}
	}
	if entries[0].id == entries[1].id || entries[0].turn.token == entries[1].turn.token {
		t.Fatal("expected independent chats and grants")
	}
	for _, local := range entries {
		checkEntrySideMessage(t, local.node, local.id, local.sibling, local.turn, local.starts, local.conn)
	}
	for i, local := range entries {
		peer := entries[1-i]
		route := "/mcp/sessions/" + local.id
		foreign := sideMessageCall(peer.sibling, "review", "foreign")
		entryResult(t, local.node.request(t, "POST", route, local.turn.token, foreign, 200), true)
		peer.node.request(t, "POST", "/mcp/sessions/"+peer.id, local.turn.token, foreign, 401)
		checkHistory(t, local.node, local.id, local.turn, true)
		checkHistory(t, local.node, peer.id, local.turn, false)
		checkHistory(t, peer.node, peer.id, local.turn, false)
		checkHistory(t, peer.node, local.id, local.turn, false)
	}
	for _, local := range entries {
		checkHistory(t, local.node, local.id, local.turn, true)
		close(local.turn.complete)
		waitSettled(t, local.conn, local.id)
		checkHistory(t, local.node, local.id, local.turn, false)
	}
}

func checkEntrySideMessage(t *testing.T, node *nodeProcess, source, sibling string, turn runnerStart, starts <-chan runnerStart, conn *pgx.Conn) {
	t.Helper()
	route := "/mcp/sessions/" + source
	body := sideMessageCall(sibling, "review", "local")
	call := func() string { return entryResult(t, node.request(t, "POST", route, turn.token, body, 200), false) }
	first := call()
	var receipt workspaceReceipt
	if json.Unmarshal([]byte(first), &receipt) != nil || receipt.MessageID == "" || receipt.SessionID != sibling {
		t.Fatal("missing local side chat message")
	}
	select {
	case receiver := <-starts:
		close(receiver.complete)
		if receiver.endpoint != node.url+"/mcp/sessions/"+sibling || receiver.token == turn.token {
			t.Fatal("wrong destination scope")
		}
	case <-time.After(15 * time.Second):
		t.Fatal("missing local recipient dispatch")
	}
	waitSettled(t, conn, sibling)
	if call() != first {
		t.Fatal("lost local send receipt")
	}
}

func TestPlatformTurnServers(t *testing.T) {
	if os.Getenv("GRASP_TEST_PLATFORM_NODE") == "1" {
		servePlatformNode(t)
		return
	}
	redis := platformRedis(t)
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
	second := b.request(t, "POST", "/submit/"+ids[0]+"/second", "", "", 200)
	next := awaitRunnerStart(t, starts, second)
	if next.token == first.token || next.worker != first.worker {
		t.Fatal("incorrect grant lifetime on Worker reuse")
	}
	checkHistory(t, b, ids[0], first, false)
	checkHistory(t, b, ids[0], next, true)
	b.request(t, "POST", "/cancel/"+ids[0]+"/"+second+"/"+uuid.NewString(), "", "", 200)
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
	return awaitRunnerStart(t, starts, turn)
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
