package plugintest

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/cmd/grasp/config"
	"github.com/cocofhu/grasp/kernel/i18n"
	"github.com/cocofhu/grasp/kernel/registry"
	executionapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	hostingapi "github.com/cocofhu/grasp/plugins/code-hosting/api"
	"github.com/cocofhu/grasp/plugins/code-hosting/api/gitref"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	conversation "github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
	projects "github.com/cocofhu/grasp/plugins/projects/workspaces"
)

// capabilities are the core services behind the plugin feature outputs.
type capabilities struct {
	groups   NodeGroups
	github   hostingapi.GitHubReferenceAccess
	endpoint hostingapi.GitHubEndpoint
	reads    conversationReads
	summary  conversationSummary
}

type conversationReads interface {
	ReadConversationReference(context.Context, string, chatref.Reference, message.ConversationHistoryRequest) (message.ConversationHistoryPage, error)
}

type conversationSummary interface {
	ConversationReferenceSummary(i18n.Tag, chatref.Reference, int) string
}

type conversationReader struct {
	conversationReads
	conversationSummary
}

type Bindings = executionapi.Bindings

// Assembly exposes the inputs passed to the session consumer by the product.
type Assembly struct {
	*registry.Host
	Bindings
}

func Assemble(t testing.TB, db *gorm.DB) Assembly {
	t.Helper()
	return AssembleWithNodeGroups(t, db, NodeGroups{})
}

// AssembleWithNodeGroups replaces contributions from node plugins that the
// isolated project fixture does not start. Services and features keep their order.
func AssembleWithNodeGroups(t testing.TB, db *gorm.DB, groups NodeGroups) Assembly {
	t.Helper()
	return assemble(t, db, capabilities{groups: groups})
}

func assemble(t testing.TB, db *gorm.DB, c capabilities) Assembly {
	t.Helper()
	h := registry.NewHost()
	out, runtime := projectOutputs(db, c)
	if err := loadFeatures(h, config.NewBootstrap(t.Context(), &config.Config{}), out, runtime); err != nil {
		t.Fatal(err)
	}
	return Assembly{Host: h, Bindings: *runtime.bindings}
}

// Runtime plugins can import their test clients (notably the MCP host).
// Supply their narrow interfaces here to avoid a circular dependency.
func (p runtimePlugins) bind(b Bindings) { *p.bindings = b }

type runtimePlugins struct {
	groups    NodeGroups
	bindings  *Bindings
	AgentLoop struct{ Project testProject }
}

type testProject struct {
	github  hostingapi.GitHubReferenceAccess
	history conversationapi.ReferenceReader
}

func (p testProject) GitHubReferences() hostingapi.GitHubReferenceAccess { return p.github }
func (p testProject) ReferenceHistory() conversationapi.ReferenceReader  { return p.history }

// The isolated harness does not mount HTTP routes.
func (p testProject) ReferenceSearch() chatref.ReferenceSearcher { return p }
func (testProject) SearchReferences(context.Context, string, string, chatref.ReferenceSearchQuery) (chatref.SearchResult, error) {
	return chatref.SearchResult{}, errors.New("HTTP search is not part of this test")
}
func (testProject) SearchLaunchReferences(context.Context, string, string, []string, chatref.ReferenceSearchQuery) (chatref.SearchResult, error) {
	return chatref.SearchResult{}, errors.New("HTTP search is not part of this test")
}

func projectOutputs(db *gorm.DB, c capabilities) (services, runtimePlugins) {
	if c.github == nil {
		c.github = func([]gitref.SessionRepo, string, string) string { return "" }
	}
	if c.reads == nil {
		c.reads = unavailableHistory{}
	}
	if c.summary == nil {
		c.summary = unavailableHistory{}
	}
	records := conversation.NewRecords(db)
	var out services
	runtime := runtimePlugins{bindings: new(Bindings), groups: c.groups}
	out.CodeHosting.GitHub.BaseURL = hostingapi.PublicGitHubAPI
	if c.endpoint.BaseURL != "" {
		out.CodeHosting.GitHub = c.endpoint
	}
	out.Storage.DB = db
	out.Storage.Ping = func(ctx context.Context) error {
		pool, err := db.DB()
		if err != nil {
			return err
		}
		return pool.PingContext(ctx)
	}
	out.Projects.LockSpace = projects.LockSpace
	out.Projects.Members = projects.ReadyMembers
	out.Conversation.LockSession = records.LockSession
	out.Conversation.Conversations = conversation.ReferenceIndex(records)
	runtime.AgentLoop.Project = testProject{c.github, conversationReader{c.reads, c.summary}}
	return out, runtime
}

// ReferenceUser is a service that uses the shared reference service.
type ReferenceUser interface {
	UseReferences(chatref.ReferenceService)
}

// GitHubOwner supplies the GitHub capability, as the Conversation service does with
// its sandbox credentials and test API.
type GitHubOwner interface {
	GitHubReferences() hostingapi.GitHubReferenceAccess
}

// UseReferences gives the services one reference service, as the composition
// root does. The Conversation service supplies the GitHub capability and pinned
// summaries; conversation history supplies reads of referenced sessions. The
// result contains the optional inputs from that same assembly.
func UseReferences(t testing.TB, db *gorm.DB, users ...ReferenceUser) Assembly {
	t.Helper()
	return useReferences(t, db, capabilities{}, users...)
}

// UseGitHub redirects the reference source to a test server at assembly time.
func UseGitHub(t testing.TB, db *gorm.DB, base string, client *http.Client, user ReferenceUser) {
	t.Helper()
	useReferences(t, db, capabilities{endpoint: hostingapi.GitHubEndpoint{BaseURL: base, Client: client}}, user)
}

func useReferences(t testing.TB, db *gorm.DB, c capabilities, users ...ReferenceUser) Assembly {
	t.Helper()
	for _, user := range users {
		if g, ok := user.(GitHubOwner); ok {
			c.github = g.GitHubReferences()
		}
		if r, ok := user.(conversationReads); ok {
			c.reads = r
		}
		if r, ok := user.(conversationSummary); ok {
			c.summary = r
		}
	}
	plugins := assemble(t, db, c)
	module := plugins.references()
	for _, user := range users {
		user.UseReferences(module)
	}
	return plugins
}

// References builds the reference service of the default plugin selection
// from db alone.
func References(t testing.TB, db *gorm.DB) chatref.ReferenceService {
	t.Helper()
	return Assemble(t, db).references()
}

func (a Assembly) references() chatref.ReferenceService {
	if a.References == nil {
		return chatref.Unavailable()
	}
	return a.References
}

// Requires skips the test when the named plugin is not in this build's selection.
func Requires(t testing.TB, name string) {
	t.Helper()
	if !Selected(name) {
		t.Skipf("plugin %s is not selected in this build", name)
	}
}

// Selected reports whether the named plugin is in this build's selection.
func Selected(name string) bool { return selectedPlugins[name] }

// unavailableHistory stands in for services a test does not use.
type unavailableHistory struct{}

func (unavailableHistory) ReadConversationReference(context.Context, string, chatref.Reference, message.ConversationHistoryRequest) (message.ConversationHistoryPage, error) {
	return message.ConversationHistoryPage{}, errors.New("conversation history is not part of this test")
}

func (unavailableHistory) ConversationReferenceSummary(i18n.Tag, chatref.Reference, int) string {
	return ""
}
