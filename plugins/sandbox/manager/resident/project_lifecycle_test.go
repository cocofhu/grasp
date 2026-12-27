package resident

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/plugins/agent/api/grants"
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/worktree"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

func TestProjectAllocationRetriesOnlyFailedStarts(t *testing.T) {
	db := newTestDB(t)
	ds := &dockerState{failRun: true}
	svc := newSandboxService(t, db, ds)
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	if _, _, err := svc.AcquireProject(ctx, "", "project", nil); err == nil {
		t.Fatal("missing owner accepted")
	}
	row, err := svc.ProjectSandbox(ctx, "alice", "project", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = svc.WaitReady(ctx, row.ID, nil); err == nil {
		t.Fatal("unavailable gateway marked ready")
	}
	ds = &dockerState{}
	svc = newSandboxService(t, db, ds)
	id := assertConcurrentProjectStart(t, svc, "project", nil)
	if id != row.ID {
		t.Fatal("new allocation for failed start")
	}
	client, release, err := svc.AcquireProject(ctx, "alice", "project", nil)
	if err != nil {
		t.Fatal(err)
	}
	release()
	sb, ok := client.(*gateway.Sandbox)
	if !ok {
		t.Fatalf("unexpected project client %T", client)
	}
	if sb.WorkspaceDir != svc.WorkspaceDir() || sb.Password == "" || sb.Password == row.Token {
		t.Fatal("retry did not rotate guest secret or preserve workspace")
	}
	env := ds.fg.LastCreateEnv()
	if env["GRASP_PROJECT_RUNTIME"] != "1" || env["AGENT_PROVIDER"] != "" || env["GIT_REPOS"] != "" {
		t.Fatal("project inherited an agent or checkout")
	}
	if _, err = svc.ProjectSandbox(ctx, "bob", "project", nil); err == nil {
		t.Fatal("different owner could access project")
	}
	if err = db.Model(&sandboxschema.Sandbox{}).Where("id = ?", id).Update("cleanup_pending", true).Error; err != nil {
		t.Fatal(err)
	}
	if _, err = svc.ProjectSandbox(ctx, "alice", "project", nil); err == nil {
		t.Fatal("admitted a project pending cleanup")
	}
}

func TestProjectWorkersShareOnlyTheirWorkspace(t *testing.T) {
	db := newTestDB(t)
	srv, port := sandboxtest.ACPServer(t)
	defer srv.Close()
	ds := &dockerState{acpPort: port}
	svc := newSandboxService(t, db, ds)
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	id := assertConcurrentProjectStart(t, svc, "project", nil)
	if err := svc.WaitReady(ctx, id, nil); err != nil {
		t.Fatal(err)
	}
	agent := agentapi.Agent{Name: "agentA", AcpBackend: clicatalog.BackendCursor, ModelBinding: sandboxTestModelBinding(), Capabilities: &grants.AgentCapabilities{Tools: []string{grants.ToolAgentHandoff}}}
	makeChat := func(name string) conversationschema.Conversation {
		t.Helper()
		row := conversationschema.Conversation{ID: name, UserID: "alice", AgentName: agent.Name, SandboxID: id, ProjectID: "project", SpaceID: "default", WorkDir: ".", ChatID: "worker-" + name, Status: sessionstate.Running}
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
		if _, err := svc.BindChat(ctx, fixtureBinding(&row), agent, ""); err != nil {
			t.Fatal(err)
		}
		return row
	}
	defer svc.disconnectSessions(id)
	a, b := makeChat("a"), makeChat("b")
	previous, sibling := svc.SessionClient(a.ID), svc.SessionClient(b.ID)
	if previous == nil || sibling == nil || previous == sibling {
		t.Fatal("worker sharing")
	}
	a.ContextResetPending = "reset"
	if err := db.Model(&a).Update("context_reset_pending", a.ContextResetPending).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.BindChat(ctx, fixtureBinding(&a), agent, ""); err != nil {
		t.Fatal(err)
	}
	if svc.SessionClient(a.ID) == previous || svc.SessionClient(b.ID) != sibling || svc.SessionClient(a.ID).SessionID() == sibling.SessionID() {
		t.Fatal("incorrect reconnect target")
	}
	if err := svc.CloseChat(ctx, fixtureBinding(&a)); err != nil {
		t.Fatal(err)
	}
	if svc.SessionClient(a.ID) != nil || svc.SessionClient(b.ID) != sibling {
		t.Fatal("incorrect close target")
	}
	if _, _, err := svc.RunChat(ctx, fixtureBinding(&a), "stale", nil, nil, nil); err == nil {
		t.Fatal("closed chat admitted")
	}
	var events strings.Builder
	if _, _, err := svc.RunChat(gateway.WithExecution(gateway.WithWorkerGeneration(ctx, sibling.WorkerGeneration()), "sibling", 1), fixtureBinding(&b), "still here", nil, nil, func(raw json.RawMessage) { events.Write(raw) }); err != nil || events.Len() == 0 {
		t.Fatalf("sibling failed: %v", err)
	}
	saved, err := svc.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	ds.setStatus(saved.Name, "exited")
	var paused uint
	svc.SetConversationSandboxPausedHook(func(sandboxID uint) { paused = sandboxID })
	svc.observeProjectPauses(ctx)
	if paused != id || svc.SessionClient(b.ID) != nil {
		t.Fatal("paused guest retained an active binding")
	}
	var observed uint
	svc.SetConversationBusyLookup(func(uint) bool { return false })
	svc.SetConversationSandboxRecoveredHook(func(id uint) { observed = id })
	svc.RecoverProjectSandboxes(ctx)
	if observed != 0 {
		t.Fatal("paused project resumed without work")
	}
	svc.SetConversationBusyLookup(func(id uint) bool { return id == saved.ID })
	svc.RecoverProjectSandboxes(ctx)
	if observed != id {
		t.Fatal("queued work did not wake paused project")
	}
}

func TestProjectBridgeRejectsMisboundDirectories(t *testing.T) {
	f := newStopFixture(t)
	row := f.row(t)
	agent := agentapi.Agent{Name: row.AgentName}
	for _, change := range []map[string]any{
		{"work_dir": "../escape"}, {"work_dir": "/root"}, {"work_dir": ".", "user_id": "bob"},
		{"user_id": "alice", "project_id": "other"}, {"project_id": "project", "chat_id": ""},
	} {
		if err := f.db.Model(&row).Updates(change).Error; err != nil {
			t.Fatal(err)
		}
		fresh := f.row(t)
		if _, err := f.sbx.BindChat(t.Context(), fixtureBinding(&fresh), agent, ""); err == nil {
			t.Fatalf("admitted %v", change)
		}
	}
	if err := f.sbx.CloseChat(t.Context(), fixtureBinding(&row)); err != nil {
		t.Fatal(err)
	}
	unlock, err := f.sbx.lockChat(t.Context(), row.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err = f.sbx.BindChat(ctx, fixtureBinding(&row), agent, ""); !errors.Is(err, context.Canceled) {
		t.Fatalf("blocked bind %v", err)
	}
}

func TestInvalidCheckoutKeepsProjectRunning(t *testing.T) {
	for _, tc := range []struct {
		name     string
		failAt   int
		snapshot bool
	}{
		{"before archive", 1, false},
		{"changed during archive", 2, false},
		{"before snapshot", 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newStopFixture(t)
			if tc.snapshot {
				f.fg.Driver = "e2b"
			}
			id := f.row(t).SandboxID
			rejected := errors.New("unexpected branch")
			checks := 0
			f.sbx.SetProjectValidator(func(_ context.Context, user, project string, sb worktree.Validator) error {
				if _, writable := sb.(worktree.Credentials); writable || user != "alice" || project != "project" {
					t.Fatal("expected read-only validation of the live project")
				}
				checks++
				if checks == tc.failAt {
					return rejected
				}
				return nil
			})
			if err := f.sbx.Stop(t.Context(), id); !errors.Is(err, rejected) {
				t.Fatalf("expected preflight rejection, got %v", err)
			}
			row := f.recovery(t)
			if checks != tc.failAt || row.Status != sandboxstate.SandboxStatusRunning || f.exec.archives != tc.failAt-1 {
				t.Fatalf("checks=%d state=%v archives=%d", checks, row.Status, f.exec.archives)
			}
			if err := f.sbx.Stop(t.Context(), id); err != nil || f.recovery(t).Status != sandboxstate.SandboxStatusStopped {
				t.Fatalf("stop after repair: %v", err)
			}
		})
	}
}

func TestProjectValidatorRunsBeforePublishingRecovery(t *testing.T) {
	f := newStopFixture(t)
	saved := f.stop(t)
	f.sbx.SetProjectValidator(func(_ context.Context, user, project string, sb worktree.Validator) error {
		if user != "alice" || project != saved.ProjectID || sb == nil {
			t.Fatal("invalid restore target")
		}
		return errors.New("missing worktree")
	})
	if err := f.sbx.Wake(t.Context(), saved.SandboxID); err == nil {
		t.Fatal("failed validation was ignored")
	}
	if row := f.recovery(t); row.Status == sandboxstate.SandboxStatusRunning || len(row.RecoveryPoints) != 1 {
		t.Fatal("invalid recovery was published or archive dropped")
	}
}

// The server can stop after a provider has allocated a guest but before it
// stores the provider-assigned ID. The reservation name disambiguates guests.
func TestProjectStartupAdoptsReservationWithoutWakingSavedProject(t *testing.T) {
	db := newTestDB(t)
	ds := &dockerState{}
	svc := newSandboxService(t, db, ds)
	seed := func(name string, status sandboxstate.SandboxStatus) uint {
		t.Helper()
		row := sandboxschema.Sandbox{Name: name, ProjectID: name, ProjectOwner: "alice", Status: status}
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
		return row.ID
	}
	reserved := seed("reservation", sandboxstate.SandboxStatusCreating)
	paused := seed(sandboxtest.LocalID("paused"), sandboxstate.SandboxStatusStopped)
	failed := seed("failed", sandboxstate.SandboxStatusCreating)
	ds.setStatus("guest", "running")
	ds.fg.SetLabel("guest", gateway.CorrelationNameKey(), "reservation")
	ds.setStatus("paused", "exited")
	svc.ReconcileOnStartup(t.Context())
	row, err := svc.Get(reserved)
	if err != nil || row.Name != sandboxtest.LocalID("guest") || !row.SupportsACP || row.Status != sandboxstate.SandboxStatusRunning {
		t.Fatalf("lost guest after restart: %v %v", row, err)
	}
	row, err = svc.Get(paused)
	if err != nil || row.Status != sandboxstate.SandboxStatusStopped {
		t.Fatal("saved workspace was disturbed on startup")
	}
	row, err = svc.Get(failed)
	if err != nil || row.Status != sandboxstate.SandboxStatusError {
		t.Fatal("failed allocation left permanently pending")
	}
	held, err := svc.AttachResident(t.Context(), reserved)
	if err != nil || held.ID != sandboxtest.LocalID("guest") {
		t.Fatalf("reattach %v: %v", held, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	svc.RunProjectRecovery(ctx, func() { t.Error("queue resumed after shutdown") })
	sweeper := NewSweeper(svc)
	sweeper.Start(ctx)
	if err := sweeper.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestProjectReadinessRetryDoesNotReplayArchive(t *testing.T) {
	f := newStopFixture(t)
	ctx := t.Context()
	f.sbx.SetBackupKeep(0)
	if f.sbx.keepRecoveryPoints() != 1 {
		t.Fatal("last recovery point could be pruned")
	}
	saved := f.stop(t)
	f.fg.RuntimeBinding = "restored-launch"
	f.sbx.conversationBridgeReady = func(context.Context, *gateway.Sandbox) error { return errors.New("still starting") }
	if err := f.sbx.Wake(ctx, saved.SandboxID); err == nil {
		t.Fatal("reported a ready bridge after failure")
	}
	if restored := f.exec.restoredArchives(); len(restored) != 1 {
		t.Fatalf("restored %d archives", len(restored))
	}
	live := f.recovery(t)
	if live.Status != sandboxstate.SandboxStatusRunning || len(live.RecoveryPoints) != 1 {
		t.Fatal("lost completed restore")
	}
	f.sbx.conversationBridgeReady = bridgeAlwaysReady
	if err := f.sbx.Wake(ctx, saved.SandboxID); err != nil {
		t.Fatal(err)
	}
	if restored := f.exec.restoredArchives(); len(restored) != 1 {
		t.Fatal("re-extracted archive over newer changes")
	}
	if dial, _, err := f.sbx.IDEUpstream(ctx, saved.SandboxID, live.ProjectOwner); err != nil || dial == nil {
		t.Fatal("restored guest missing IDE", err)
	}
	f.fg.SetStatus(live.Name, "")
	if _, _, err := f.sbx.IDEUpstream(ctx, saved.SandboxID, live.ProjectOwner); err == nil {
		t.Fatal("offered stale IDE after guest vanished")
	}
}

func TestProjectReadinessFailureCanBeRetriedWithoutAnAgent(t *testing.T) {
	db := newTestDB(t)
	ds := &dockerState{}
	svc := newSandboxService(t, db, ds)
	svc.conversationBridgeReady = func(context.Context, *gateway.Sandbox) error { return errors.New("bridge unavailable") }
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	if _, _, err := svc.AcquireProject(ctx, "alice", "project", nil); err == nil {
		t.Fatal("opened a failed guest")
	}
	svc = newSandboxService(t, db, &dockerState{})
	client, release, err := svc.AcquireProject(ctx, "alice", "project", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	sb, ok := client.(*gateway.Sandbox)
	if !ok {
		t.Fatalf("unexpected project client %T", client)
	}
	if sb.Password == "" || sb.WorkspaceDir == "" {
		t.Fatal("retried without guest credentials or cwd")
	}
	cancelled, stop := context.WithCancel(ctx)
	stop()
	if _, _, err = svc.AcquireProject(cancelled, "alice", "project", nil); err == nil {
		t.Fatal("acquired locked workspace after cancellation")
	}
}
