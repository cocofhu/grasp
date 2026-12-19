package preview_test

import (
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/preview"
	"github.com/cocofhu/grasp/internal/preview/previewtest"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/sandboxgw/sandboxtest"
)

func TestArtifactSourceRequiresAnActiveBindingAndReportsExportFailureInThatChat(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	ctx := t.Context()
	var missing *preview.Service
	if _, _, err := missing.OpenArtifactSource(ctx, "chat", "file"); err == nil {
		t.Fatal("exported without manager")
	}
	gateway := sandboxtest.New(t)
	manager := sandbox.NewManager(gateway.Client(), sandbox.ManagerOptions{InstallationID: sandboxtest.InstallationID, WorkspaceDir: "/root/workspace"})
	svc := previewtest.New(db, manager, preview.Options{})
	project := "project"
	sb := models.Sandbox{ProjectID: &project, ProjectOwner: "owner", Name: sandboxtest.LocalID("resident"), Status: "running"}
	if err := db.Create(&sb).Error; err != nil {
		t.Fatal(err)
	}
	chat := models.Conversation{ID: "chat", ProjectID: project, UserID: "owner", SandboxID: sb.ID, Status: models.ConversationStatusRunning}
	if err := db.Create(&chat).Error; err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"other", "chat"} {
		if _, session, err := svc.OpenArtifactSource(ctx, id, "report.md"); err == nil || session != "" {
			t.Fatalf("export from missing chat or resident: %q %v", session, err)
		}
	}
	gateway.Seed(sb.Name)
	gateway.SetEndpoints(sb.Name, map[string]string{"session": "127.0.0.1:34567"})
	for _, path := range []string{"report\n.md", "/tmp/report\n.md"} {
		stream, session, err := svc.OpenArtifactSource(ctx, chat.ID, path)
		if err == nil || stream != nil || session != chat.ID {
			t.Fatalf("invalid export path returned stream=%v session=%q err=%v", stream, session, err)
		}
	}
}
