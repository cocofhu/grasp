package agentloop

import (
	"context"
	"errors"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/kernel/registry"
	"github.com/cocofhu/grasp/plugins/agent-loop/execution/references"
	sessionapp "github.com/cocofhu/grasp/plugins/agent-loop/execution/session"
	"github.com/cocofhu/grasp/plugins/agent-loop/history"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	credential "github.com/cocofhu/grasp/plugins/agent/credentials"
	"github.com/cocofhu/grasp/plugins/agent/credentials/api/envauth"
	hostingapi "github.com/cocofhu/grasp/plugins/code-hosting/api"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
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
	DB                  *gorm.DB
	MCP                 *mcp.Host
	Blobs               blob.Store
	Usage               usageinput.Reporter
	Credentials         *credential.Service `cap:"agent.credentials"`
	Catalog             Catalog             `cap:"agent.catalog"`
	Queues              *turnqueue.PendingStore
	Repositories        *repositories.Service    `cap:"projects.repositories"`
	Lookup              envauth.RepositoryLookup `cap:"projects.lookup"`
	ExecutionRecords    *turnqueue.ExecutionRecords
	ExecutionResidents  sandboxrecords.ExecutionResidents
	FileDeliveryReplies conversationapi.FileDeliveryReplies
	CheckMembership     func(context.Context, string) error `cap:"identity.membership"`
}

type Outputs struct {
	Project        *Project `cap:"agent-loop.project"`
	SessionSource  mcp.SessionSource
	LookupAttached chatref.AttachmentLookup `cap:"agent-loop.attached-reference"`
	CreateSession  toolapi.Handler          `cap:"agent-loop.create-session"`
	ListSessions   toolapi.Handler          `cap:"agent-loop.list-sessions"`
	SendMessage    toolapi.Handler          `cap:"agent-loop.send-message"`
	GetMessages    toolapi.Handler          `cap:"agent-loop.get-messages"`
	GetHistory     toolapi.Handler          `cap:"agent-loop.get-history"`

	StoreInteraction func(context.Context, string, string, []message.ReactQuestion, []message.ReactForm) error `cap:"agent-loop.store-interaction"`
}

func Register(_ registry.Env, in Inputs) (Outputs, error) {
	refs := references.New(in.ExecutionRecords.Active, history.ReferenceInstructions)
	access := sessionapp.BindingLookup{
		ChatBinding: in.ExecutionRecords.Active.ChatBinding, Residents: in.ExecutionResidents,
		Agents: in.Catalog, CheckMembership: in.CheckMembership,
	}
	reader := history.New(in.ExecutionRecords.Active, access.History)
	project := &Project{in: in, refs: refs, reader: reader, access: access}
	return Outputs{
		Project:       project,
		CreateSession: project.sessionTool((*sessionapp.Service).CreateSessionTool),
		ListSessions:  project.sessionTool((*sessionapp.Service).ListSessionsTool),
		SendMessage:   project.sessionTool((*sessionapp.Service).SendMessageTool),
		GetMessages:   project.sessionTool((*sessionapp.Service).GetMessagesTool),
		StoreInteraction: func(ctx context.Context, id, token string, questions []message.ReactQuestion, forms []message.ReactForm) error {
			if project.sessions == nil {
				return errors.New("conversation unavailable")
			}
			if err := in.MCP.RequireSession(id, token); err != nil {
				return err
			}
			return project.sessions.StoreInteraction(ctx, id, questions, forms)
		},
		SessionSource:  access.Capabilities,
		LookupAttached: reader.LookupAttached,
		GetHistory:     history.GetHistory(in.MCP.RequireSession, reader.ReadConversationHistory),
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

func (p *Project) sessionTool(run func(*sessionapp.Service, context.Context, toolapi.Invocation) (string, bool)) toolapi.Handler {
	return func(ctx context.Context, call toolapi.Invocation) (string, bool) {
		if p.sessions == nil {
			return "session unavailable", true
		}
		return run(p.sessions, ctx, call)
	}
}
