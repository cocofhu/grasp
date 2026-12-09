package session

import (
	"path/filepath"
	"testing"

	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/modelconfig/modelconfigtest"
	"github.com/cocofhu/grasp/internal/plugintest"
	"github.com/cocofhu/grasp/internal/sandboxgw/sandboxtest"
	"github.com/cocofhu/grasp/internal/sandboxops"
	"github.com/cocofhu/grasp/internal/sandboxops/resident"
	"gorm.io/gorm"
)

type SandboxService = resident.Service
type SandboxOptions = resident.Options
type ChatSwitch = sandboxops.ChatSwitch

var (
	NewSandboxService            = resident.New
	ErrChatModelUnknown          = sandboxops.ErrChatModelUnknown
	fakeACPServer                = sandboxtest.ACPServer
	fakeACPServerWithConnectGate = sandboxtest.ACPServerWithConnectGate
	fakeACPServerFrames          = sandboxtest.ACPServerFrames
	insertSoloModelConfig        = modelconfigtest.SaveSoloModelConfiguration
	waitFor                      = sandboxtest.WaitFor
	sandboxTestModelBinding      = sandboxtest.FixtureModelBinding
	sandboxTestModelResolver     = sandboxtest.ResolveFixtureModel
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

func init() { plugintest.Register() }
