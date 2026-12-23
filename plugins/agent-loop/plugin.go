package agentloop

import (
	"context"
	"sync/atomic"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/kernel/lifecycle"
	"github.com/cocofhu/grasp/kernel/registry"
	"github.com/cocofhu/grasp/plugins/agent-loop/browser"
	"github.com/cocofhu/grasp/plugins/agent-loop/codexlogin"
	"github.com/cocofhu/grasp/plugins/agent-loop/execution/references"
	sessionapp "github.com/cocofhu/grasp/plugins/agent-loop/execution/session"
	"github.com/cocofhu/grasp/plugins/agent-loop/history"
	"github.com/cocofhu/grasp/plugins/agent-loop/preview"
	execution "github.com/cocofhu/grasp/plugins/agent-loop/settings"
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	credential "github.com/cocofhu/grasp/plugins/agent/credentials"
	"github.com/cocofhu/grasp/plugins/agent/credentials/api/envauth"
	agent "github.com/cocofhu/grasp/plugins/agent/settings"
	hostingapi "github.com/cocofhu/grasp/plugins/code-hosting/api"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	records "github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
	mcp "github.com/cocofhu/grasp/plugins/mcp/host"
	"github.com/cocofhu/grasp/plugins/projects/repositories"
	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
	"github.com/cocofhu/grasp/plugins/sandbox/runtime"
	"github.com/cocofhu/grasp/plugins/storage/blob"
)

type Catalog interface {
	Get(string) (agentapi.Agent, bool)
	Effective(agentapi.Agent) agentapi.Agent
}

type Inputs struct {
	CodexLogin      agent.CodexLoginConfig
	Browser         execution.BrowserConfig
	DB              *gorm.DB
	MCP             *mcp.Host
	Blobs           blob.Store
	Credentials     *credential.Service `cap:"agent.credentials"`
	Logins          *runtime.CodexLoginHub
	Catalog         Catalog `cap:"agent.catalog"`
	Queues          *turnqueue.PendingStore
	Repositories    *repositories.Service    `cap:"projects.repositories"`
	Lookup          envauth.RepositoryLookup `cap:"projects.lookup"`
	Records         records.Records
	GitHubClient    hostingapi.GitHubReferences         `cap:"code-hosting.github"`
	CheckMembership func(context.Context, string) error `cap:"identity.membership"`
}

type Outputs struct {
	StartLogins    func(context.Context)
	GitHub         hostingapi.GitHubReferenceAccess
	History        conversationapi.ReferenceReader
	StartPreview   func(PreviewSandbox) (*browser.Service, *preview.Service)
	BindReferences func(*registry.Host)
	Issues         *preview.Issues `cap:"agent-loop.issues"`
	Sessions       func(sessionapp.ConversationResidents) *sessionapp.Service
}

func Register(env registry.Env, in Inputs) (Outputs, error) {
	cfg := in.CodexLogin
	// Install credential hooks at server startup. Only begin polling once
	// the project has reconciled the running sandboxes.
	var manager *codexlogin.Module
	env.OnStart(func(context.Context) (lifecycle.Stop, error) {
		manager = codexlogin.New(in.Credentials, in.Logins, codexlogin.Config{
			RefreshLead: cfg.CodexRefreshLead(), CheckInterval: cfg.CodexCheckInterval(), AuthBaseURL: cfg.CodexAuthBaseURL(),
		})
		return func(context.Context) error { manager.Stop(); return nil }, nil
	})
	refs := references.New(in.Records, in.Repositories, func(repos []reporef.SessionRepo, owner, repo string) string {
		return runtime.GitHubReferenceToken(in.Credentials.ResolveGitValue, in.Lookup, repos, owner, repo)
	}, history.ReferenceInstructions)
	refs.UseGitHubClient(in.GitHubClient)
	// MCP authorization stays unavailable until the live preview service is bound.
	var live atomic.Pointer[preview.Service]
	reader := history.New(in.Records, func(id string) (sandboxapi.PreviewBinding, bool) {
		service := live.Load()
		if service == nil {
			return sandboxapi.PreviewBinding{}, false
		}
		row, _, ok := service.ConversationMCPBinding(id)
		return row, ok
	})
	return Outputs{
		GitHub:  refs.GitHubReferences(),
		History: refs.ReferenceReader(reader),
		StartPreview: func(manager PreviewSandbox) (*browser.Service, *preview.Service) {
			desktop, service := openPreview(in, manager)
			live.Store(service)
			in.MCP.SetConversationHistoryProvider(reader)
			return desktop, service
		},
		BindReferences: func(host *registry.Host) {
			sources := chatref.BindReferences(host)
			refs.UseReferences(sources)
			reader.UseReferences(sources)
		},
		StartLogins: func(ctx context.Context) { manager.Start(ctx) },
		Issues:      preview.NewIssues(in.DB, in.Blobs),
		Sessions: func(residents sessionapp.ConversationResidents) *sessionapp.Service {
			return sessionapp.New(in.DB, residents, in.Catalog, in.Repositories,
				sessionapp.WithReferences(refs), sessionapp.WithQueueStore(in.Queues), sessionapp.WithMembershipCheck(in.CheckMembership))
		},
	}, nil
}
