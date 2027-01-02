package session

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	conversationops "github.com/cocofhu/grasp/plugins/agent-loop/execution"
	"github.com/cocofhu/grasp/plugins/agent-loop/execution/session/sessiontest"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/modelconfigtest"
	repositoryapi "github.com/cocofhu/grasp/plugins/projects/repositories/api"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	"github.com/cocofhu/grasp/plugins/sandbox/manager/resident"
	"github.com/cocofhu/grasp/plugins/storage/database"
	"github.com/cocofhu/grasp/plugins/usage/ledgertest"
)

func fixtureBearer(chat string) string { return "fixture-" + chat }

// New uses real queue guards and resident locks in package-local tests.
func New(db *gorm.DB, sbx ConversationResidents, agents conversationAgentCatalog, repositories repositoryapi.Repositories, opts ...Option) *Service {
	return openFixtureService(sessiontest.Stores(db, repositories), sbx, agents, opts...)
}

func openFixtureService(stores conversationops.SessionStores, sbx ConversationResidents, agents conversationAgentCatalog, opts ...Option) *Service {
	stores.Usage = ledgertest.Writer(stores.DB)
	svc := Open(stores, sbx, agents, nil, opts...)
	svc.requireTool = func(ctx context.Context, id, token, name string) error {
		row, err := svc.ChatBinding(ctx, id)
		if err != nil || token != fixtureBearer(row.ChatID) {
			return errors.New("unverified fixture")
		}
		return nil
	}
	return svc
}

type conversationChatter = sessiontest.Chatter

func (s *Service) SetChatterForTest(c conversationChatter) { s.backend = sessiontest.Backend{Chat: c} }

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
	return databasetest.Temporary(t)
}

func turnFixture(t *testing.T, maxConversation int, root string) *Service {
	t.Helper()
	acp, port := fakeACPServer(t)
	t.Cleanup(acp.Close)
	db, err := databasetest.OpenWithFiles(databasetest.Postgres(t), filepath.Join(root, "payloads"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close(db) })
	s, _, _, _, _ := openConversationFixture(t, db, port, maxConversation, nil)
	return s
}
