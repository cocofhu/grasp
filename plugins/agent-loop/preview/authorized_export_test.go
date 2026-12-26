package preview_test

import (
	"context"
	"errors"
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/agent-loop/preview"
	"github.com/cocofhu/grasp/plugins/agent-loop/preview/previewtest"
	"github.com/cocofhu/grasp/plugins/artifact"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

func TestArtifactSourceRequiresAnActiveBindingAndReportsExportFailureInThatChat(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	ctx := t.Context()
	var missing *preview.Service
	if _, _, err := artifact.BindWorkspace(missing.ActiveWorkspace).OpenArtifactSource(ctx, "chat", "file"); err == nil {
		t.Fatal("exported without manager")
	}
	testGateway := sandboxtest.New(t)
	manager := gateway.NewManager(testGateway.Client(), gateway.ManagerOptions{InstallationID: sandboxtest.InstallationID, WorkspaceDir: "/root/workspace"})
	var access error
	accessLookup := previewtest.Bindings(db)
	accessLookup.CheckMembership = func(_ context.Context, owner string) error {
		if owner != "owner" {
			t.Fatalf("unexpected owner %q", owner)
		}
		return access
	}
	svc := previewtest.New(db, manager, preview.Options{Allocation: accessLookup.Allocation})
	files := artifact.BindWorkspace(svc.ActiveWorkspace)
	project := "project"
	sb := sandboxschema.Sandbox{ProjectID: project, ProjectOwner: "owner", Name: sandboxtest.LocalID("resident"), Status: "running"}
	if err := db.Create(&sb).Error; err != nil {
		t.Fatal(err)
	}
	chat := conversationschema.Conversation{ID: "chat", ProjectID: project, UserID: "owner", SandboxID: sb.ID, Status: sessionstate.Running}
	if err := db.Create(&chat).Error; err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"other", "chat"} {
		if _, session, err := files.OpenArtifactSource(ctx, id, "report.md"); err == nil || session != "" {
			t.Fatalf("export from missing chat or resident: %q %v", session, err)
		}
	}
	testGateway.Seed(sb.Name)
	testGateway.SetEndpoints(sb.Name, map[string]string{"session": "127.0.0.1:34567"})
	for _, path := range []string{"report\n.md", "/tmp/report\n.md"} {
		stream, session, err := files.OpenArtifactSource(ctx, chat.ID, path)
		if err == nil || stream != nil || session != chat.ID {
			t.Fatalf("invalid export path returned stream=%v session=%q err=%v", stream, session, err)
		}
	}
	access = errors.New("account disabled")
	if _, session, err := files.OpenArtifactSource(ctx, chat.ID, "report.md"); err == nil || session != "" {
		t.Fatal("retained a binding after revocation")
	}
}
