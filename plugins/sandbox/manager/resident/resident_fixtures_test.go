package resident

import (
	"path/filepath"
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/modelconfigtest"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	sandboxops "github.com/cocofhu/grasp/plugins/sandbox/manager"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

type ConversationError = apperr.Error
type SandboxService = Service
type SandboxOptions = Options
type ErrSandboxLimit = sandboxops.ErrSandboxLimit

var (
	NewSandboxService = New
	newRestoreChat    = sandboxtest.NewRestoreChat
)

var (
	fakeACPServer                 = sandboxtest.ACPServer
	fakeACPServerWithConnectGate  = sandboxtest.ACPServerWithConnectGate
	fakeACPServerFrames           = sandboxtest.ACPServerFrames
	fakeACPServerFramesOnChat     = sandboxtest.ACPServerFramesOnChat
	fakeACPServerStream           = sandboxtest.ACPServerStream
	fakeACPServerGatedStream      = sandboxtest.ACPServerGatedStream
	insertConversationModelConfig = modelconfigtest.SaveConversationModelConfiguration
	waitFor                       = sandboxtest.WaitFor
	sandboxTestModelBinding       = sandboxtest.FixtureModelBinding
	sandboxTestModelResolver      = sandboxtest.ResolveFixtureModel
	serviceGitValue               = sandboxtest.FixtureRepositoryCredential
)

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
