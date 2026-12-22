package session

import (
	"path/filepath"
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/storage/database"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/modelconfigtest"
	"github.com/cocofhu/grasp/plugins/sandbox/manager/resident"
)

type SandboxService = resident.Service
type SandboxOptions = resident.Options

var (
	NewSandboxService             = resident.New
	fakeACPServer                 = sandboxtest.ACPServer
	fakeACPServerWithConnectGate  = sandboxtest.ACPServerWithConnectGate
	fakeACPServerFrames           = sandboxtest.ACPServerFrames
	insertConversationModelConfig = modelconfigtest.SaveConversationModelConfiguration
	waitFor                       = sandboxtest.WaitFor
	sandboxTestModelBinding       = sandboxtest.FixtureModelBinding
	sandboxTestModelResolver      = sandboxtest.ResolveFixtureModel
)

type restoreChat struct {
	*sandboxtest.RestoreChat
	started chan string
	release chan struct{}
}

func newRestoreChat(blocking bool) *restoreChat {
	fake := sandboxtest.NewRestoreChat(blocking)
	return &restoreChat{RestoreChat: fake, started: fake.Started, release: fake.Release}
}

func (c *restoreChat) seen() []string { return c.Seen() }

func newTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "svc.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() {
		_ = database.Close(db)
	})
	return db
}
