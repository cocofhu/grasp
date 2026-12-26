package agentloop

import (
	"context"
	"errors"
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	sessionapp "github.com/cocofhu/grasp/plugins/agent-loop/execution/session"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversation "github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

func TestArtifactSourceRequiresAnActiveBindingAndReportsExportFailureInThatChat(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	ctx := t.Context()
	var missing Project
	if _, ok := missing.ActiveWorkspace(ctx, "chat"); ok {
		t.Fatal("exported without manager")
	}
	testGateway := sandboxtest.New(t)
	manager := gateway.NewManager(testGateway.Client(), gateway.ManagerOptions{InstallationID: sandboxtest.InstallationID, WorkspaceDir: "/root/workspace"})
	var access error
	accessLookup := sessionapp.BindingLookup{ChatBinding: conversation.NewRecords(db).ChatBinding, Residents: sandboxrecords.NewRecords(db)}
	accessLookup.CheckMembership = func(_ context.Context, owner string) error {
		if owner != "owner" {
			t.Fatalf("unexpected owner %q", owner)
		}
		return access
	}
	svc := Project{access: accessLookup, manager: manager}
	project := "project"
	sb := sandboxschema.Sandbox{ProjectID: project, ProjectOwner: "owner", Name: sandboxtest.LocalID("resident"), Status: "running"}
	if err := db.Create(&sb).Error; err != nil {
		t.Fatal(err)
	}
	chat := conversationschema.Conversation{ID: "chat", ProjectID: project, UserID: "owner", SandboxID: sb.ID, Status: sessionstate.Running}
	if err := db.Create(&chat).Error; err != nil {
		t.Fatal(err)
	}
	if _, ok := svc.ActiveWorkspace(ctx, "other"); ok {
		t.Fatal("exported from a missing chat")
	}
	workspace, ok := svc.ActiveWorkspace(ctx, chat.ID)
	if !ok || workspace.SessionID != chat.ID || workspace.Reader == nil {
		t.Fatal("missing workspace for active chat")
	}
	if _, err := workspace.Reader(ctx); err == nil {
		t.Fatal("exported from a missing resident")
	}
	testGateway.Seed(sb.Name)
	testGateway.SetEndpoints(sb.Name, map[string]string{"session": "127.0.0.1:34567"})
	open, err := workspace.Reader(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"report\n.md", "/tmp/report\n.md"} {
		if stream, err := open(ctx, path); err == nil || stream != nil {
			t.Fatalf("invalid export path returned stream=%v err=%v", stream, err)
		}
	}
	access = errors.New("account disabled")
	if _, ok := svc.ActiveWorkspace(ctx, chat.ID); ok {
		t.Fatal("retained a binding after revocation")
	}
}
