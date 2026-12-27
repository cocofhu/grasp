package artifacttest

import (
	"context"
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/artifact"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	records "github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
)

// New binds the production catalog for isolated file tests. Fixtures can create
// files without seeding a parent chat, so only the write lock is a substitute.
func New(t testing.TB, db *gorm.DB, limit int64) *artifact.Module {
	t.Helper()
	sessions := records.NewRecords(db)
	m, err := artifact.New(artifact.Inputs{
		Project: Project{}, DB: db, MaxFileBytes: limit, ArtifactPins: sessions, ArtifactSessions: sessions.ArtifactSessions,
		LockSession: func(context.Context, string) error { return nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// Project provides a single turn without a live sandbox for catalog tests.
type Project struct{}

func (Project) ActiveWorkspace(context.Context, string) (attachments.Workspace, bool) {
	return attachments.Workspace{}, false
}
func (Project) CurrentConversationTurn(context.Context, string) (attachments.Turn, error) {
	return attachments.Turn{SessionID: "chat", TurnID: "turn"}, nil
}
func (Project) NotifySession(string) {}

func (Project) RequireTool(context.Context, string, string, string) error { return nil }
