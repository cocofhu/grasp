package resident

import (
	"context"
	"errors"
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/agent/api/grants"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	sandboxops "github.com/cocofhu/grasp/plugins/sandbox/manager"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

func TestSandboxDeleteFailureKeepsCleanupRowAndScope(t *testing.T) {
	db := newTestDB(t)
	ds := &dockerState{}
	s := newSandboxService(t, db, ds)
	const sessionID = "delete-failure"
	row := &sandboxschema.Sandbox{
		Name:   sandboxtest.LocalID("grasp-sb-delete-failure"),
		Status: sandboxstate.SandboxStatusRunning, ProjectOwner: "alice", ProjectID: "shop",
	}
	if err := db.Create(row).Error; err != nil {
		t.Fatal(err)
	}
	ds.setStatus(row.Name, "running")
	ds.host.SetActiveSession(sessionID, &grants.AgentCapabilities{})
	var destroyedIDs []uint
	s.SetConversationSandboxDestroyHook(func(id uint) { destroyedIDs = append(destroyedIDs, id) })

	deleteErr := errors.New("resident row delete failed")
	const callback = "test:fail_resident_row_delete"
	if err := db.Callback().Delete().Before("gorm:delete").Register(callback, func(tx *gorm.DB) {
		if tx.Statement.Table == "sandboxes" {
			tx.AddError(deleteErr)
		}
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Callback().Delete().Remove(callback) })

	if err := s.Destroy(context.Background(), row.ID); !errors.Is(err, deleteErr) {
		t.Fatalf("destroy error = %v, want %v", err, deleteErr)
	}
	var saved sandboxschema.Sandbox
	if err := db.First(&saved, row.ID).Error; err != nil || saved.Status != sandboxstate.SandboxStatusStopped || !saved.CleanupPending {
		t.Fatalf("released record: status=%q cleanup=%v err=%v", saved.Status, saved.CleanupPending, err)
	}
	if len(destroyedIDs) != 1 || destroyedIDs[0] != row.ID {
		t.Fatalf("Conversation destroy hook = %v", destroyedIDs)
	}
	if active := ds.host.ActiveCaps(sessionID); active == nil {
		t.Fatalf("scope released before deletion committed, grants = %+v", active)
	}
}

type projectBindings struct {
	conversationapi.ProjectSessions
	current conversationapi.ChatBinding
}

func (b *projectBindings) ChatBinding(_ context.Context, id string) (conversationapi.ChatBinding, error) {
	if id != b.current.ID {
		return conversationapi.ChatBinding{}, errors.New("missing conversation")
	}
	return b.current, nil
}

func TestSandboxScopeRechecksInjectedConversationAndCurrentOwner(t *testing.T) {
	db := newTestDB(t)
	row := sandboxschema.Sandbox{Name: "guest", ProjectID: "project", ProjectOwner: "alice", Status: sandboxstate.SandboxStatusRunning}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	stores := sandboxtest.ResidentStores(db)
	sessions := &projectBindings{ProjectSessions: stores.Sessions, current: conversationapi.ChatBinding{
		ID: "chat", ChatID: "gateway", ToolToken: "fixture", Running: true,
		ProjectID: row.ProjectID, UserID: row.ProjectOwner, SandboxID: row.ID,
	}}
	stores.Sessions = sessions
	resolve := sandboxops.SessionScopeSource(stores, nil)
	if _, live, owned := resolve("unknown"); live || owned {
		t.Fatal("missing conversation was claimed")
	}
	if token, live, owned := resolve(" chat "); !live || !owned || token != sessions.current.ToolToken {
		t.Fatal("valid injected binding rejected")
	}
	sessions.current.Running = false
	if token, live, owned := resolve("chat"); live || !owned || token != "" {
		t.Fatal("inactive conversation retained access")
	}
	sessions.current.Running = true
	if err := db.Model(&row).Update("project_owner", "bob").Error; err != nil {
		t.Fatal(err)
	}
	if token, live, owned := resolve("chat"); live || !owned || token != "" {
		t.Fatal("stale owner retained access")
	}
}
