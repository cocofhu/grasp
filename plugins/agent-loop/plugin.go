package agentloop

import (
	"context"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/kernel/lifecycle"
	"github.com/cocofhu/grasp/kernel/registry"
	"github.com/cocofhu/grasp/plugins/agent-loop/codexlogin"
	"github.com/cocofhu/grasp/plugins/agent-loop/execution/references"
	sessionapp "github.com/cocofhu/grasp/plugins/agent-loop/execution/session"
	"github.com/cocofhu/grasp/plugins/agent-loop/history"
	"github.com/cocofhu/grasp/plugins/agent-loop/preview"
	previewsettings "github.com/cocofhu/grasp/plugins/agent-loop/preview/settings"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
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
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
	"github.com/cocofhu/grasp/plugins/sandbox/runtime"
	"github.com/cocofhu/grasp/plugins/storage/blob"
	"github.com/cocofhu/grasp/plugins/usage/api/usageinput"
)

type Catalog interface {
	Get(string) (agentapi.Agent, bool)
	Effective(agentapi.Agent) agentapi.Agent
}

type Inputs struct {
	Preview             previewsettings.PolicyOptions
	CodexLogin          agent.CodexLoginConfig
	DB                  *gorm.DB
	MCP                 *mcp.Host
	Blobs               blob.Store
	Usage               usageinput.Reporter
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
	GetHistory    toolapi.Handler `cap:"agent-loop.get-history"`
	Issues        *preview.Issues `cap:"agent-loop.issues"`
}

func Register(env registry.Env, in Inputs) (Outputs, error) {
	policy, _, err := preview.NewPolicy(in.Preview)
	if err != nil {
		return Outputs{}, err
	}
	cfg := in.CodexLogin
	// Install credential hooks at server startup. Only begin polling once
	// the project has reconciled the running sandboxes.
	var manager *codexlogin.Module
	env.OnStart(func(context.Context) (lifecycle.Stop, error) {
		manager = codexlogin.New(in.Credentials, in.Logins, codexlogin.Config{
			RefreshLead: cfg.CodexRefreshLead(), CheckInterval: cfg.CodexCheckInterval(), AuthBaseURL: cfg.CodexAuthBaseURL(),
		})
		in.Logins.SetSource(manager)
		return func(context.Context) error { manager.Stop(); return nil }, nil
	})
	refs := references.New(in.ExecutionRecords.Active, history.ReferenceInstructions)
	access := sessionapp.BindingLookup{
		ChatBinding: in.ExecutionRecords.Active.ChatBinding, Residents: in.ExecutionResidents,
		Agents: in.Catalog, CheckMembership: in.CheckMembership,
	}
	reader := history.New(in.ExecutionRecords.Active, access.History)
	return Outputs{
		Project:       &Project{in: in, previewPolicy: policy, refs: refs, reader: reader, access: access},
		SessionSource: access.Capabilities,
		GetHistory:    history.GetHistory(in.MCP.RequireSession, reader.ReadConversationHistory),
		StartLogins:   func(ctx context.Context) { manager.Start(ctx) },
		Issues:        preview.NewIssues(in.DB, in.Blobs),
	}, nil
}

// Each reference part requests just its own reader during installation.
// Products without that part do not construct the corresponding adapter.
func (p *Project) RepositoryAccess() hostingapi.RepositoryAccess {
	return runtime.RepositoryAccess(p.in.Credentials.ResolveGitValue, p.in.Lookup)
}
func (p *Project) ReferenceHistory() conversationapi.ReferenceReader {
	return p.refs.ReferenceReader(p.reader)
}
func (p *Project) ReferenceScopes() chatref.ReferenceScopes { return p.refs }
