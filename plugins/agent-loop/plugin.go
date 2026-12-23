package agentloop

import (
	"context"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/kernel/lifecycle"
	"github.com/cocofhu/grasp/kernel/registry"
	"github.com/cocofhu/grasp/plugins/agent-loop/codexlogin"
	sessionapp "github.com/cocofhu/grasp/plugins/agent-loop/execution/session"
	"github.com/cocofhu/grasp/plugins/agent-loop/preview"
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	credential "github.com/cocofhu/grasp/plugins/agent/credentials"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	"github.com/cocofhu/grasp/plugins/projects/repositories"
	"github.com/cocofhu/grasp/plugins/sandbox/runtime"
	"github.com/cocofhu/grasp/plugins/storage/blob"
)

type Catalog interface {
	Get(string) (agentapi.Agent, bool)
	Effective(agentapi.Agent) agentapi.Agent
}

type Inputs struct {
	Config          *config.Config
	DB              *gorm.DB
	Blobs           blob.Store
	Credentials     *credential.Service
	Logins          *runtime.CodexLoginHub
	Catalog         Catalog `cap:"agent.catalog"`
	Queues          *turnqueue.PendingStore
	Repositories    *repositories.Service
	CheckMembership func(context.Context, string) error `cap:"identity.membership"`
}

type Outputs struct {
	StartLogins func(context.Context)
	Issues      *preview.Issues
	Sessions    func(sessionapp.ConversationResidents) *sessionapp.Service
}

func Register(env registry.Env, in Inputs) (Outputs, error) {
	cfg := in.Config
	// Install credential hooks at server startup. Only begin polling once
	// the project has reconciled the running sandboxes.
	var manager *codexlogin.Module
	env.OnStart(func(context.Context) (lifecycle.Stop, error) {
		manager = codexlogin.New(in.Credentials, in.Logins, codexlogin.Config{
			RefreshLead: cfg.CodexRefreshLead(), CheckInterval: cfg.CodexCheckInterval(), AuthBaseURL: cfg.CodexAuthBaseURL(),
		})
		return func(context.Context) error { manager.Stop(); return nil }, nil
	})
	return Outputs{
		StartLogins: func(ctx context.Context) { manager.Start(ctx) },
		Issues:      preview.NewIssues(in.DB, in.Blobs),
		Sessions: func(residents sessionapp.ConversationResidents) *sessionapp.Service {
			return sessionapp.New(in.DB, residents, in.Catalog, in.Repositories,
				sessionapp.WithQueueStore(in.Queues), sessionapp.WithMembershipCheck(in.CheckMembership))
		},
	}, nil
}
