package agentloop

import (
	"context"
	"sync/atomic"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/kernel/lifecycle"
	"github.com/cocofhu/grasp/kernel/registry"
	"github.com/cocofhu/grasp/plugins/agent-loop/codexlogin"
	"github.com/cocofhu/grasp/plugins/agent-loop/execution/references"
	"github.com/cocofhu/grasp/plugins/agent-loop/history"
	"github.com/cocofhu/grasp/plugins/agent-loop/preview"
	execution "github.com/cocofhu/grasp/plugins/agent-loop/settings"
	"github.com/cocofhu/grasp/plugins/agent/api/grants"
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	credential "github.com/cocofhu/grasp/plugins/agent/credentials"
	"github.com/cocofhu/grasp/plugins/agent/credentials/api/envauth"
	agent "github.com/cocofhu/grasp/plugins/agent/settings"
	hostingapi "github.com/cocofhu/grasp/plugins/code-hosting/api"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	mcp "github.com/cocofhu/grasp/plugins/mcp/host"
	"github.com/cocofhu/grasp/plugins/projects/repositories"
	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
	"github.com/cocofhu/grasp/plugins/sandbox/runtime"
	"github.com/cocofhu/grasp/plugins/storage/blob"
)

type Catalog interface {
	Get(string) (agentapi.Agent, bool)
	Effective(agentapi.Agent) agentapi.Agent
}

type Inputs struct {
	CodexLogin          agent.CodexLoginConfig
	Browser             execution.BrowserConfig
	DB                  *gorm.DB
	MCP                 *mcp.Host
	Blobs               blob.Store
	Credentials         *credential.Service `cap:"agent.credentials"`
	Logins              *runtime.CodexLoginHub
	Catalog             Catalog `cap:"agent.catalog"`
	Queues              *turnqueue.PendingStore
	Repositories        *repositories.Service    `cap:"projects.repositories"`
	Lookup              envauth.RepositoryLookup `cap:"projects.lookup"`
	ExecutionRecords    *turnqueue.ExecutionRecords
	ExecutionResidents  sandboxrecords.ExecutionResidents
	FileDeliveryReplies conversationapi.FileDeliveryReplies
	CheckMembership     func(context.Context, string) error `cap:"identity.membership"`
}

type Outputs struct {
	StartLogins   func(context.Context)
	Project       *Project `cap:"agent-loop.project"`
	SessionSource mcp.SessionSource
	Issues        *preview.Issues `cap:"agent-loop.issues"`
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
	refs := references.New(in.ExecutionRecords.Active, in.Repositories, history.ReferenceInstructions)
	// MCP authorization stays unavailable until the live preview service is bound.
	var live atomic.Pointer[preview.Service]
	reader := history.New(in.ExecutionRecords.Active, func(id string) (sandboxapi.PreviewBinding, bool) {
		service := live.Load()
		if service == nil {
			return sandboxapi.PreviewBinding{}, false
		}
		row, _, ok := service.ConversationMCPBinding(id)
		return row, ok
	})
	return Outputs{
		Project: &Project{in: in, refs: refs, reader: reader, live: &live},
		SessionSource: func(id string) (*grants.AgentCapabilities, bool) {
			service := live.Load()
			if service == nil {
				return nil, false
			}
			_, caps, ok := service.ConversationMCPBinding(id)
			return caps, ok
		},
		StartLogins: func(ctx context.Context) { manager.Start(ctx) },
		Issues:      preview.NewIssues(in.DB, in.Blobs),
	}, nil
}

// Each reference part requests just its own reader during installation.
// Products without that part do not construct the corresponding adapter.
func (p *Project) GitHubReferences() hostingapi.GitHubReferenceAccess {
	return func(repos []reporef.SessionRepo, owner, repo string) string {
		return runtime.GitHubReferenceToken(p.in.Credentials.ResolveGitValue, p.in.Lookup, repos, owner, repo)
	}
}
func (p *Project) ReferenceHistory() conversationapi.ReferenceReader {
	return p.refs.ReferenceReader(p.reader)
}
func (p *Project) ReferenceSearch() chatref.ReferenceSearcher { return p.refs }
