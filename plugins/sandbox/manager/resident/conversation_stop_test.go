package resident

import (
	"context"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationrecords "github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
	"github.com/cocofhu/grasp/plugins/storage/objectstore"
)

func fixtureBinding(row *conversationschema.Conversation) conversationapi.ChatBinding {
	return conversationrecords.BindingFor((*conversationapi.Session)(row))
}

// workspaceExec stands in for tar inside the guest.
type workspaceExec struct {
	mu        sync.Mutex
	archive   string
	failTar   bool
	restored  []string
	archives  int
	failUntar bool
	guestBusy bool
	trims     []string
}

func (w *workspaceExec) run(_ context.Context, command string, stdin io.Reader) ([]byte, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	switch {
	case strings.Contains(command, "'--stamp'"):
		return []byte(strings.Repeat("a", 64)), nil
	case strings.Contains(command, "'sh' '-s' '--'"):
		w.trims = append(w.trims, command)
		return []byte(`{"cachedKiB":4194304,"freedKiB":3145728}`), nil
	case strings.Contains(command, "'bash' '-s' '--'"):
		w.archives++
		if !strings.Contains(command, "'node_modules'") {
			return nil, errors.New("dependency directories were archived")
		}
		if w.failTar {
			return nil, errors.New("tar: read error")
		}
		return []byte(w.archive), nil
	case strings.Contains(command, "-xzf"):
		b, _ := io.ReadAll(stdin)
		if w.failUntar {
			return []byte("tar: corrupt archive"), errors.New("exit 2")
		}
		w.restored = append(w.restored, string(b))
	}
	return nil, nil
}

func (w *workspaceExec) restoredArchives() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]string(nil), w.restored...)
}

type stopFixture struct {
	sbx   *SandboxService
	fg    *sandboxtest.FakeGateway
	db    *gorm.DB
	exec  *workspaceExec
	store objectstore.Store
	id    string
}

func newStopFixture(t *testing.T) *stopFixture {
	t.Helper()
	return newStopFixtureWithMax(t, 2)
}

func newStopFixtureWithMax(t *testing.T, maxSandboxes int) *stopFixture {
	t.Helper()
	db := newTestDB(t)
	ds := &dockerState{}
	sbx := newLimitedService(t, db, ds, maxSandboxes)
	store, err := databasetest.NewBucket(t.TempDir(), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	sbx.SetBackupStore(store)
	exec := &workspaceExec{archive: "workspace-archive-v1"}
	ds.fg.Commands.Set(exec.run)
	ds.fg.Busy = func() bool { exec.mu.Lock(); defer exec.mu.Unlock(); return exec.guestBusy }
	projectID := "project"
	row := sandboxschema.Sandbox{ProjectID: projectID, ProjectOwner: "alice", Name: sandboxtest.LocalID("project-sandbox"), Status: sandboxstate.SandboxStatusRunning, Token: "project-token", SupportsACP: true}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	ds.setStatus(row.Name, "running")
	chat := conversationschema.Conversation{ID: "chat-a", UserID: "alice", AgentName: "agentA", ProjectID: projectID, SpaceID: "default", WorkDir: ".", ChatID: "a", SandboxID: row.ID, Status: sessionstate.Running}
	if err := db.Create(&chat).Error; err != nil {
		t.Fatal(err)
	}
	return &stopFixture{sbx: sbx, fg: ds.fg, db: db, exec: exec, store: store, id: chat.ID}
}

func (f *stopFixture) row(t *testing.T) conversationschema.Conversation {
	t.Helper()
	var row conversationschema.Conversation
	if err := f.db.First(&row, "id = ?", f.id).Error; err != nil {
		t.Fatal(err)
	}
	return row
}

func (f *stopFixture) waitStatus(t *testing.T, status sessionstate.Status) conversationschema.Conversation {
	t.Helper()
	waitFor(t, "session "+string(status), func() bool { return f.row(t).Status == status })
	return f.row(t)
}

func (f *stopFixture) stop(t *testing.T) conversationschema.Conversation {
	t.Helper()
	if err := f.sbx.Stop(t.Context(), f.row(t).SandboxID); err != nil {
		t.Fatal(err)
	}
	if f.recovery(t).Status != sandboxstate.SandboxStatusStopped {
		t.Fatal("project was not saved")
	}
	return f.waitStatus(t, sessionstate.Running)
}

func (f *stopFixture) resume(t *testing.T) {
	t.Helper()
	if err := f.sbx.Wake(t.Context(), f.row(t).SandboxID); err != nil {
		t.Fatal(err)
	}
	if err := f.db.Model(&conversationschema.Conversation{}).Where("id = ?", f.id).Update("status", sessionstate.Running).Error; err != nil {
		t.Fatal(err)
	}
}

func (f *stopFixture) keepAlive(t *testing.T, on bool) {
	t.Helper()
	if err := f.sbx.SetKeepAlive(t.Context(), f.row(t).SandboxID, on); err != nil {
		t.Fatal(err)
	}
}

func (f *stopFixture) recovery(t *testing.T) *sandboxschema.Sandbox {
	t.Helper()
	row, err := f.sbx.Get(f.row(t).SandboxID)
	if err != nil {
		t.Fatal(err)
	}
	return (*sandboxschema.Sandbox)(row)
}

func TestChatRejectsStaleModelGroupWithSameModelName(t *testing.T) {
	f := newStopFixture(t)
	row := f.row(t)
	before := fixtureBinding(&row)
	if err := f.db.Model(&row).Update("current_configuration_id", "other-group").Error; err != nil {
		t.Fatal(err)
	}
	if _, err := f.sbx.BindChat(t.Context(), before, agentapi.Agent{Name: row.AgentName}, "medium"); err == nil || !strings.Contains(err.Error(), "no longer current") {
		t.Fatalf("bound a stale model group: %v", err)
	}
}

func TestRotatedChatRejectsDelayedBindAndIgnoresDelayedClose(t *testing.T) {
	f := newStopFixture(t)
	row := f.row(t)
	old := fixtureBinding(&row)
	if err := f.db.Model(&row).Update("chat_id", "replacement-worker").Error; err != nil {
		t.Fatal(err)
	}
	if _, err := f.sbx.BindChat(t.Context(), old, agentapi.Agent{Name: row.AgentName}, ""); err == nil || !strings.Contains(err.Error(), "no longer current") {
		t.Fatalf("bound a stale grant: %v", err)
	}
	if err := f.sbx.CloseChat(t.Context(), old); err != nil {
		t.Fatalf("closed the current worker from a stale grant: %v", err)
	}
}

func TestRestoreProjectRetainsDirtyWorkspaceAndUsesNoAgent(t *testing.T) {
	f := newStopFixture(t)
	f.stop(t)
	saved := f.recovery(t)
	if len(saved.RecoveryPoints) != 1 || saved.ProjectID != "project" || saved.ProjectOwner != "alice" {
		t.Fatalf("bad save: %+v", saved)
	}
	f.resume(t)
	if got := f.row(t).ContextResetPending; got != message.ContextRestore {
		t.Fatalf("restored context=%q", got)
	}
	if restored := f.exec.restoredArchives(); len(restored) != 1 || restored[0] != f.exec.archive {
		t.Fatalf("restored=%v", restored)
	}
	if got := f.recovery(t); got.Status != sandboxstate.SandboxStatusRunning || got.ID != saved.ID || got.Token != saved.Token {
		t.Fatal("project identity changed on resume")
	}
}

func TestFailedProjectSaveLeavesWorkspaceLive(t *testing.T) {
	f := newStopFixture(t)
	f.exec.failTar = true
	if err := f.sbx.Stop(t.Context(), f.recovery(t).ID); err == nil {
		t.Fatal("save failure ignored")
	}
	if row := f.recovery(t); row.Status != sandboxstate.SandboxStatusRunning || len(row.RecoveryPoints) != 1 || !row.RecoveryPoints[0].Deleting {
		t.Fatalf("bad state %+v", row)
	}
}

func TestCorruptProjectArchiveNeverStartsOrDeletesTheSavedPoint(t *testing.T) {
	f := newStopFixture(t)
	f.stop(t)
	before := f.recovery(t)
	key := before.RecoveryPoints[0].Key
	if err := f.store.Delete(t.Context(), key); err != nil {
		t.Fatal(err)
	}
	if err := f.sbx.EnsureRunningByName(t.Context(), before.Name); err == nil {
		t.Fatal("missing archive accepted")
	}
	if after := f.recovery(t); after.Status != sandboxstate.SandboxStatusStopped || len(after.RecoveryPoints) != 1 || after.RecoveryPoints[0].Key != key {
		t.Fatalf("lost recovery point %+v", after)
	}
}
