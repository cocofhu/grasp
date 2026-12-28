package session_test

import (
	"errors"
	"net/http"
	"path/filepath"
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/plugins/agent-loop/execution/session"
	"github.com/cocofhu/grasp/plugins/agent-loop/execution/session/sessiontest"
	conversationcodes "github.com/cocofhu/grasp/plugins/conversation/api/errcodes"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

func TestSandboxResourcesKeepSessionPinAndCheckLiveProject(t *testing.T) {
	for _, scenario := range []struct {
		name         string
		selected     string
		user         string
		running      bool
		wantNotFound bool
	}{
		{name: "current project", selected: "current", user: "owner", running: true},
		{name: "other project", selected: "other", user: "owner", wantNotFound: true},
		{name: "unowned guest", selected: "unowned", user: "owner", wantNotFound: true},
		{name: "wrong owner", selected: "foreign", user: "owner", wantNotFound: true},
		{name: "no project guest", user: "owner"},
		{name: "missing guest", selected: "missing", user: "owner"},
		{name: "another account", selected: "current", user: "other", wantNotFound: true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "conversation-resources.db"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := database.Close(db); err != nil {
					t.Error(err)
				}
			})
			ids := seedResourceProjects(t, db)
			row := conversationschema.Conversation{ID: "session", UserID: "owner", ProjectID: "project", AgentName: "alice", PreviewArtifact: &attachments.FileRef{ID: "spec", Revision: 2}, SandboxID: ids[scenario.selected], Status: sessionstate.Running}
			if err := db.Create(&row).Error; err != nil {
				t.Fatal(err)
			}
			got, err := session.Open(sessiontest.Stores(db, nil), nil, nil, nil).SandboxResources(row.ID, scenario.user)
			if scenario.wantNotFound {
				var coded *apperr.Error
				if !errors.As(err, &coded) || coded.Code != conversationcodes.SessionNotFound || coded.Status != http.StatusNotFound {
					t.Fatalf("authorization error = %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got.SessionID != row.ID || got.Running != scenario.running || got.PreviewArtifact == nil || *got.PreviewArtifact != *row.PreviewArtifact {
				t.Fatalf("resources = %+v, want session pin and running=%v", got, scenario.running)
			}
		})
	}
}

func seedResourceProjects(t *testing.T, db *gorm.DB) map[string]uint {
	t.Helper()
	residents := []sandboxschema.Sandbox{
		{ID: 101, Name: "current", Status: sandboxstate.SandboxStatusRunning, ProjectID: "project", ProjectOwner: "owner"},
		{ID: 102, Name: "other", ProjectID: "elsewhere", ProjectOwner: "owner"},
		{ID: 103, Name: "unowned"},
		{ID: 104, Name: "foreign", ProjectID: "foreign", ProjectOwner: "other"},
	}
	ids := map[string]uint{"missing": 200}
	for _, resident := range residents {
		if err := db.Create(&resident).Error; err != nil {
			t.Fatal(err)
		}
		ids[resident.Name] = resident.ID
	}
	return ids
}
