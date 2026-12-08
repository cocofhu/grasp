package resident

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/modelconfig/modelconfigtest"
	"github.com/cocofhu/grasp/internal/sandboxgw/sandboxtest"
	"github.com/cocofhu/grasp/internal/sandboxops"
	"gorm.io/gorm"
)

type SoloError = apperr.Error
type SandboxService = Service
type SandboxOptions = Options
type ErrSandboxLimit = sandboxops.ErrSandboxLimit

var (
	NewSandboxService   = New
	ErrChatModelUnknown = sandboxops.ErrChatModelUnknown
	newRestoreChat      = sandboxtest.NewRestoreChat
)

var (
	fakeACPServer                = sandboxtest.ACPServer
	fakeACPServerWithConnectGate = sandboxtest.ACPServerWithConnectGate
	fakeACPServerFrames          = sandboxtest.ACPServerFrames
	fakeACPServerFramesOnChat    = sandboxtest.ACPServerFramesOnChat
	fakeACPServerStream          = sandboxtest.ACPServerStream
	fakeACPServerGatedStream     = sandboxtest.ACPServerGatedStream
	insertSoloModelConfig        = modelconfigtest.SaveSoloModelConfiguration
	waitFor                      = sandboxtest.WaitFor
	sandboxTestModelBinding      = sandboxtest.FixtureModelBinding
	sandboxTestModelResolver     = sandboxtest.ResolveFixtureModel
	serviceGitValue              = sandboxtest.FixtureRepositoryCredential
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

func hasCode(err error, code apperr.Code) bool {
	var coded *apperr.Error
	return errors.As(err, &coded) && coded.Code == code
}
