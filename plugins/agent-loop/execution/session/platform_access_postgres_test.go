package session_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/agent-loop/execution/session"
	"github.com/cocofhu/grasp/plugins/agent-loop/history"
	grantsapi "github.com/cocofhu/grasp/plugins/agent/api/grants"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	"github.com/cocofhu/grasp/plugins/agent/catalog/agentcatalogtest"
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	turnqueueschema "github.com/cocofhu/grasp/plugins/conversation/queue/schema"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	records "github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
	"github.com/cocofhu/grasp/plugins/storage/database"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
	"github.com/cocofhu/grasp/plugins/storage/tenant"
)

const historyTool = "get_history"

type platformGateway struct {
	onInspect func()
	launch    string
	offline   bool
}

func (g *platformGateway) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Method != http.MethodGet || r.URL.Path != "/api/v1/sandboxes/instance" {
		return nil, errors.New("unexpected gateway request")
	}
	if g.onInspect != nil {
		g.onInspect()
	}
	data, err := json.Marshal(gateway.GWSandbox{ID: "instance", RuntimeBinding: g.launch,
		Status: sandboxstate.SandboxGatewayRunning, RunnerOnline: !g.offline})
	if err != nil {
		return nil, err
	}
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(data))}, nil
}

type platformFixture struct {
	a, b             *gorm.DB
	accessA, accessB *turnqueue.PlatformAccess
	first, second    turnqueue.PlatformTurn
	writers          map[string]*turnqueue.PendingStore
	lookup           session.BindingLookup
	gw               *platformGateway
	disabled         bool
	logs             bytes.Buffer
	files            string
}

func newPlatformFixture(t *testing.T) *platformFixture {
	t.Helper()
	f := &platformFixture{gw: &platformGateway{launch: "launch-one"}, files: t.TempDir()}
	cfg := config.DatabaseConfig{Driver: config.DatabaseDriverPostgres, DSN: databasetest.PostgresDSN(t)}
	trace := logger.New(log.New(&f.logs, "", 0), logger.Config{LogLevel: logger.Info})
	open := func() *gorm.DB {
		db, err := databasetest.OpenWithFiles(cfg, filepath.Join(f.files, "payloads"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = database.Close(db) })
		return db.Session(&gorm.Session{Logger: trace})
	}
	f.a, f.b = open(), open()
	f.writers = map[string]*turnqueue.PendingStore{}
	sb := sandboxrecord.Resident{Name: "gw_pool_aW5zdGFuY2U", ProjectOwner: "alice", ProjectID: "shared-project", Status: sandboxstate.SandboxStatusRunning}
	if err := sandboxrecords.NewRecords(f.a).InsertAdmitted(t.Context(), &sb); err != nil {
		t.Fatal(err)
	}
	catalog := agentcatalogtest.New(filepath.Join(f.files, "agents"))
	if err := catalog.Save(agentapi.Agent{Name: "reader", AcpBackend: clicatalog.BackendCursor,
		Capabilities: &grantsapi.AgentCapabilities{Tools: []string{historyTool, grantsapi.ToolAskForm}}}); err != nil {
		t.Fatal(err)
	}
	seed := func(suffix string) turnqueue.PlatformTurn {
		chat := conversationapi.Session{ID: "session-" + suffix, ChatID: "chat-" + suffix, UserID: sb.ProjectOwner,
			ProjectID: sb.ProjectID, SandboxID: sb.ID, AgentName: "reader", Status: sessionstate.Running}
		if err := records.NewRecords(f.a).CreateSession(&chat); err != nil {
			t.Fatal(err)
		}
		target := turnqueue.PlatformTurn{SessionID: chat.ID, TurnID: "turn-" + suffix, WorkerGeneration: "worker-" + suffix, Claim: "claim-" + suffix, Epoch: 1}
		f.add(t, target)
		return target
	}
	f.first, f.second = seed("one"), seed("two")
	server := func(db *gorm.DB) *turnqueue.PlatformAccess {
		f.lookup = session.BindingLookup{ChatBinding: records.NewRecords(db).ChatBinding, Residents: sandboxrecords.NewRecords(db), Agents: catalog,
			CheckMembership: func(_ context.Context, user string) error {
				if f.disabled || user != sb.ProjectOwner {
					return errors.New("inactive member")
				}
				return nil
			},
		}
		return f.lookup.PlatformAccess(db, gateway.NewPoolClient("pool", "", "https://fixture.invalid", f.gw, nil))
	}
	f.accessA, f.accessB = server(f.a), server(f.b)
	return f
}

func platformPending(t *testing.T, target turnqueue.PlatformTurn, cancelled bool) []turnqueue.PendingTurn {
	t.Helper()
	payload, err := json.Marshal(map[string]any{"ID": target.TurnID, "Claim": target.Claim, "WorkerGeneration": target.WorkerGeneration, "CancelOnResume": cancelled})
	if err != nil {
		t.Fatal(err)
	}
	return []turnqueue.PendingTurn{{ID: target.TurnID, Started: true, Payload: payload}}
}

func (f *platformFixture) add(t *testing.T, target turnqueue.PlatformTurn) {
	t.Helper()
	writer := turnqueue.NewPendingStore(f.a).Fenced()
	if err := writer.Save(target.SessionID, platformPending(t, target, false)); err != nil {
		t.Fatal(err)
	}
	f.writers[target.SessionID] = writer
}

func (f *platformFixture) end(t *testing.T, target turnqueue.PlatformTurn) {
	t.Helper()
	if err := f.writers[target.SessionID].Save(target.SessionID, nil); err != nil {
		t.Fatal(err)
	}
}

func (f *platformFixture) cancel(t *testing.T, target turnqueue.PlatformTurn) {
	t.Helper()
	if err := f.writers[target.SessionID].Save(target.SessionID, platformPending(t, target, true)); err != nil {
		t.Fatal(err)
	}
}

func issuePlatform(t *testing.T, a *turnqueue.PlatformAccess, target turnqueue.PlatformTurn) turnqueue.RunnerToken {
	t.Helper()
	token, err := a.Issue(t.Context(), target, []string{historyTool})
	if err != nil || token.ForRunner() == "" {
		t.Fatalf("issue: %v", err)
	}
	return token
}

func TestPlatformAccessPostgresHandoff(t *testing.T) {
	f := newPlatformFixture(t)
	ctx := t.Context()
	first, second := issuePlatform(t, f.accessA, f.first), issuePlatform(t, f.accessB, f.second)
	if first.ForRunner() == second.ForRunner() {
		t.Fatal("token shared by two Chats")
	}
	f.checkStorage(t, f.first, first)
	f.checkStorage(t, f.second, second)
	// The second controller has an independent connection pool and no
	// reference to the issuer's token. Exercise a real, read-only provider.
	reader := history.New(records.NewRecords(f.b), f.lookup.History)
	call := func(target turnqueue.PlatformTurn, token turnqueue.RunnerToken, want bool) {
		t.Helper()
		get := history.GetHistory(func(id, _ string) error {
			if id != target.SessionID {
				return turnqueue.ErrPlatformAccess
			}
			return f.accessB.Authorize(ctx, target.SessionID, token.ForRunner(), historyTool)
		}, reader.ReadConversationHistory)
		reply, failed := get(ctx, toolapi.Invocation{SessionID: target.SessionID})
		if failed == want || want && !strings.Contains(reply, target.SessionID) || !want && strings.Contains(reply, target.SessionID) {
			t.Fatal("unexpected history authorization or response")
		}
		if strings.Contains(reply, token.ForRunner()) {
			t.Fatal("bearer in tool response")
		}
	}
	call(f.first, first, true)
	call(f.second, first, false)
	call(f.first, second, false)
	f.end(t, f.first)
	call(f.first, first, false)
	call(f.second, second, true)
	next := f.first
	next.Claim, next.TurnID, next.Epoch = "next-claim", "next-turn", 2
	f.add(t, next)
	later := issuePlatform(t, f.accessB, next)
	call(next, first, false)
	call(next, later, true)
	// Cancellation revokes access immediately, even before the owner
	// has finished settling the worker.
	f.cancel(t, next)
	call(next, later, false)
	call(f.second, second, true)
	for _, token := range []turnqueue.RunnerToken{first, second, later} {
		if strings.Contains(f.logs.String(), token.ForRunner()) {
			t.Fatal("plaintext in SQL logs")
		}
		err := filepath.WalkDir(f.files, func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			data, err := os.ReadFile(path)
			if bytes.Contains(data, []byte(token.ForRunner())) {
				t.Fatal("plaintext in persistent configuration or payload")
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

func (f *platformFixture) checkStorage(t *testing.T, target turnqueue.PlatformTurn, token turnqueue.RunnerToken) {
	t.Helper()
	var row turnqueueschema.ChatExecution
	if err := f.b.Where("session_id = ?", target.SessionID).Take(&row).Error; err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(token.ForRunner()))
	if !bytes.Equal(row.PlatformDigest, sum[:]) || row.PlatformBinding == nil || row.PlatformBinding.Target.TurnID != target.TurnID || row.PlatformBinding.Target.OperationID != gateway.TurnOperation(target.TurnID) || row.PlatformBinding.Target.WorkerGeneration != target.WorkerGeneration || row.PlatformExpiresAt <= 0 {
		t.Fatal("missing platform binding, digest or expiry")
	}
	var raw string
	if err := f.b.Raw("SELECT row_to_json(r)::text FROM chat_executions r WHERE session_id = ?", target.SessionID).Scan(&raw).Error; err != nil {
		t.Fatal(err)
	}
	response, err := json.Marshal([]any{token, row.PlatformGrant})
	if err != nil || string(response) != "[{},{}]" {
		t.Fatal("exposed grant in JSON")
	}
	if strings.Contains(raw+fmt.Sprintf("%v %+v %#v", token, token, token), token.ForRunner()) {
		t.Fatal("exposed bearer in storage or diagnostics")
	}
}

func TestPlatformAccessPostgresBoundaries(t *testing.T) {
	f := newPlatformFixture(t)
	ctx := t.Context()
	token := issuePlatform(t, f.accessA, f.first).ForRunner()

	for name, change := range map[string]func(*turnqueue.PlatformTurn){
		"worker":  func(v *turnqueue.PlatformTurn) { v.WorkerGeneration = "other" },
		"turn":    func(v *turnqueue.PlatformTurn) { v.TurnID = "other" },
		"claim":   func(v *turnqueue.PlatformTurn) { v.Claim = "other" },
		"epoch":   func(v *turnqueue.PlatformTurn) { v.Epoch++ },
		"session": func(v *turnqueue.PlatformTurn) { v.SessionID = f.first.SessionID },
	} {
		t.Run(name, func(t *testing.T) {
			changed := f.second
			change(&changed)
			if got, err := f.accessB.Issue(ctx, changed, []string{historyTool}); err == nil || got.ForRunner() != "" {
				t.Fatal("accepted mismatched execution")
			}
		})
	}
	deny := func(ctx context.Context, bearer, tool string) {
		t.Helper()
		if !errors.Is(f.accessB.Authorize(ctx, f.first.SessionID, bearer, tool), turnqueue.ErrPlatformAccess) {
			t.Fatal("expected access denial")
		}
	}
	bound, caps, err := f.accessB.BindCall(ctx, f.first.SessionID, token)
	if err != nil || len(caps.Tools) != 1 || !caps.HasTool(historyTool) {
		t.Fatal("discovery exceeded issued grants")
	}
	if turnqueue.CheckPlatformCall(bound, f.first.SessionID, f.first.TurnID) != nil ||
		turnqueue.CheckPlatformCall(bound, f.second.SessionID, f.first.TurnID) == nil ||
		turnqueue.CheckPlatformCall(bound, f.first.SessionID, "later") == nil {
		t.Fatal("provider lost its original turn binding")
	}
	caps.Tools[0] = grantsapi.ToolAskForm
	deny(ctx, token, grantsapi.ToolAskForm)
	deny(ctx, token, "")
	deny(ctx, "legacy-fixture", historyTool)
	deny(ctx, "", historyTool)
	deny(ctx, token+" ", historyTool)
	deny(tenant.Bind(ctx, tenant.Principal{TenantID: database.TenantID(f.a), Subject: "mallory"}), token, historyTool)
	deny(tenant.Bind(ctx, tenant.Principal{TenantID: "other", Subject: "alice"}), token, historyTool)
	f.gw.launch = "replacement"
	deny(ctx, token, historyTool)
	f.gw.launch = "launch-one"
	f.gw.offline = true
	deny(ctx, token, historyTool)
	f.gw.offline = false
	f.gw.onInspect = func() { f.disabled = true }
	deny(ctx, token, historyTool)
	f.gw.onInspect = nil
	f.disabled = false
	for _, scope := range [][]string{nil, {"not_a_tool"}, {historyTool, grantsapi.ToolAgentHandoff}} {
		if got, err := f.accessB.Issue(ctx, f.second, scope); err == nil || got.ForRunner() != "" {
			t.Fatal("issued out-of-scope grant")
		}
	}
	if err := f.accessB.Authorize(ctx, f.first.SessionID, token, historyTool); err != nil {
		t.Fatal(err)
	}
	if err := f.a.Model(&turnqueueschema.ChatExecution{}).Where("session_id = ?", f.first.SessionID).UpdateColumn("platform_expires_at", 1).Error; err != nil {
		t.Fatal(err)
	}
	deny(ctx, token, historyTool)
	if err := f.b.Transaction(func(tx *gorm.DB) error {
		if turnqueue.CheckPlatformCall(database.WithTx(bound, tx), f.first.SessionID, "") == nil {
			return errors.New("delayed tool retained its expired grant")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestPlatformAccessPostgresConcurrentIssue(t *testing.T) {
	f := newPlatformFixture(t)
	results := make(chan turnqueue.RunnerToken, 2)
	var wg sync.WaitGroup
	for _, a := range []*turnqueue.PlatformAccess{f.accessA, f.accessB} {
		wg.Go(func() {
			token, err := a.Issue(t.Context(), f.first, []string{historyTool})
			if err != nil && (!errors.Is(err, turnqueue.ErrPlatformAccess) || token.ForRunner() != "") {
				t.Errorf("unexpected issue result: %v", err)
			}
			results <- token
		})
	}
	wg.Wait()
	close(results)
	count := 0
	for token := range results {
		if token.ForRunner() != "" {
			count++
			f.checkStorage(t, f.first, token)
		}
	}
	if count != 1 {
		t.Fatalf("committed issuances = %d", count)
	}
}

func TestPlatformAccessPostgresCancellation(t *testing.T) {
	f := newPlatformFixture(t)
	ctx := t.Context()
	token := issuePlatform(t, f.accessA, f.first).ForRunner()

	f.gw.offline = true
	f.disabled = true
	f.cancel(t, f.first)
	f.disabled = false
	f.gw.offline = false
	if f.accessA.Authorize(ctx, f.first.SessionID, token, historyTool) == nil {
		t.Fatal("cancelled bearer reused")
	}
	var row turnqueueschema.ChatExecution
	if err := f.a.Where("session_id = ?", f.first.SessionID).Take(&row).Error; err != nil {
		t.Fatal(err)
	}
	if len(row.PlatformDigest) != 0 || row.PlatformExpiresAt != 0 || row.Claim == nil {
		t.Fatal("cancel did not clear only the grant")
	}
	// End the operation while the issuing controller is verifying the
	// launch. Its pending issuance must observe the committed cancellation.
	f.gw.onInspect = sync.OnceFunc(func() {
		f.cancel(t, f.second)
	})
	if got, err := f.accessB.Issue(ctx, f.second, []string{historyTool}); err == nil || got.ForRunner() != "" {
		t.Fatal("issued across cancellation")
	}
	f.gw.onInspect = nil
	for _, target := range []turnqueue.PlatformTurn{f.first, f.second} {
		got, err := f.accessB.Issue(ctx, target, []string{historyTool})
		if err == nil || got.ForRunner() != "" {
			t.Fatal("issued after cancellation")
		}
	}
}

func TestPlatformAccessPostgresLiveChecks(t *testing.T) {
	f := newPlatformFixture(t)
	ctx := t.Context()
	token := issuePlatform(t, f.accessA, f.first).ForRunner()
	catalog := agentcatalogtest.New(filepath.Join(f.files, "agents"))
	agent, ok := catalog.Get("reader")
	if !ok {
		t.Fatal("missing agent")
	}
	agent.Capabilities = &grantsapi.AgentCapabilities{Tools: []string{grantsapi.ToolAskForm}}
	if err := catalog.Save(agent); err != nil {
		t.Fatal(err)
	}
	if f.accessB.Authorize(ctx, f.first.SessionID, token, historyTool) == nil {
		t.Fatal("removed grant retained")
	}
	agent.Capabilities = &grantsapi.AgentCapabilities{Tools: []string{historyTool}}
	if err := catalog.Save(agent); err != nil {
		t.Fatal(err)
	}
	if err := f.accessB.Authorize(ctx, f.first.SessionID, token, historyTool); err != nil {
		t.Fatal(err)
	}
	store := records.NewRecords(f.a)
	old, err := store.Load(f.first.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	restarted := *old
	restarted.ChatID = "restarted"
	if ok, err := store.TransitionChat(ctx, old, &restarted); err != nil || !ok {
		t.Fatalf("restart: %v", err)
	}
	if f.accessB.Authorize(ctx, f.first.SessionID, token, historyTool) == nil {
		t.Fatal("replaced Chat retained access")
	}
	if err := f.b.Model(&turnqueueschema.ChatExecution{}).Where("session_id = ?", f.second.SessionID).UpdateColumn("expires_at", 0).Error; err != nil {
		t.Fatal(err)
	}
	if got, err := f.accessA.Issue(ctx, f.second, []string{historyTool}); err == nil || got.ForRunner() != "" {
		t.Fatal("issued for a non-current operation")
	}
}

func TestPlatformAccessPostgresCommitBoundary(t *testing.T) {
	f := newPlatformFixture(t)
	ctx := t.Context()
	if err := f.a.Transaction(func(tx *gorm.DB) error {
		got, err := f.accessA.Issue(database.WithTx(ctx, tx), f.first, []string{historyTool})
		if !errors.Is(err, turnqueue.ErrPlatformAccess) || got.ForRunner() != "" {
			return errors.New("released a token inside an uncommitted transaction")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// Refuse the grant update after minting. No candidate can escape a
	// failed write, and another attempt can address the same unissued row.
	if err := f.b.Exec("ALTER TABLE chat_executions ADD CONSTRAINT fixture_abort CHECK (platform_digest IS NULL)").Error; err != nil {
		t.Fatal(err)
	}
	got, err := f.accessA.Issue(ctx, f.first, []string{historyTool})
	if err == nil || got.ForRunner() != "" {
		t.Fatal("received an uncommitted token")
	}
	if err := f.b.Exec("ALTER TABLE chat_executions DROP CONSTRAINT fixture_abort").Error; err != nil {
		t.Fatal(err)
	}
	token := issuePlatform(t, f.accessA, f.first)
	if err := database.Close(f.a); err != nil {
		t.Fatal(err)
	}
	if err := f.accessB.Authorize(ctx, f.first.SessionID, token.ForRunner(), historyTool); err != nil {
		t.Fatal("lost committed grant when issuer exited")
	}
	if err := f.b.Model(&turnqueueschema.ChatExecution{}).Where("session_id = ?", f.first.SessionID).UpdateColumn("expires_at", 0).Error; err != nil {
		t.Fatal(err)
	}
	successor := turnqueue.NewPendingStore(f.b).Fenced()
	before, err := successor.ReadQueue(ctx, f.first.SessionID, true)
	if err != nil {
		t.Fatal(err)
	}
	successor.Expect(before)
	next := f.first
	next.Claim, next.Epoch = "replacement", 2
	if err := successor.Save(next.SessionID, platformPending(t, next, false)); err != nil {
		t.Fatal(err)
	}
	if err := f.accessB.Authorize(ctx, next.SessionID, token.ForRunner(), historyTool); err != nil {
		t.Fatal("takeover lost the original operation")
	}
	if err := successor.Save(next.SessionID, platformPending(t, next, true)); err != nil {
		t.Fatal(err)
	}
	if f.accessB.Authorize(ctx, f.first.SessionID, token.ForRunner(), historyTool) == nil {
		t.Fatal("replacement failed to revoke")
	}
}

// A saved Assistant from before the share_artifact retirement must still
// start a turn. Requesting the retired grant explicitly must still fail.
func TestPlatformAccessPostgresLegacyAgent(t *testing.T) {
	f := newPlatformFixture(t)
	path := filepath.Join(f.files, "agents", "reader", "agent.json")
	legacy := []byte(`{"acpBackend":"cursor","capabilities":{"tools":["get_history","share_artifact"]}}`)
	if err := os.WriteFile(path, legacy, 0600); err != nil {
		t.Fatal(err)
	}
	a, ok := f.lookup.Agents.Get("reader")
	if !ok || a.Capabilities == nil || !a.Capabilities.HasTool(historyTool) {
		t.Fatal("legacy Agent lost its active tools")
	}
	if token, err := f.accessA.Issue(t.Context(), f.first, a.Capabilities.Tools); err != nil || token.ForRunner() == "" {
		t.Fatalf("issue turn token for legacy Agent: %v", err)
	}
	for _, tool := range []string{grantsapi.ToolShareArtifact, grantsapi.ToolAskForm} {
		if token, err := f.accessB.Issue(t.Context(), f.second, []string{tool}); !errors.Is(err, turnqueue.ErrPlatformAccess) || token.ForRunner() != "" {
			t.Fatalf("issued unavailable or ungranted tool %q: %v", tool, err)
		}
	}
	if data, err := os.ReadFile(path); err != nil || !bytes.Equal(data, legacy) {
		t.Fatal("launch rewrote the saved Agent", err)
	}
}
