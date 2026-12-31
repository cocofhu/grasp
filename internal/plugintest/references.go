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
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	conversation "github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/turn"
	"github.com/cocofhu/grasp/plugins/http/mount"
	previewapi "github.com/cocofhu/grasp/plugins/preview/api"
	"github.com/cocofhu/grasp/plugins/projects/repositories"
	projects "github.com/cocofhu/grasp/plugins/projects/workspaces"
	"github.com/cocofhu/grasp/plugins/sandbox/api/sshaccess"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
)

// capabilities are the core services behind the plugin feature outputs.
type capabilities struct {
	inputs   NodeInputs
	endpoint hostingapi.GitHubEndpoint
	reads    conversationReads
	summary  conversationSummary
	scopes   chatref.ReferenceScopes
}

type conversationReads interface {
	LookupAttached(context.Context, i18n.Tag, string, string) (chatref.Reference, error)
	ReadConversationReference(context.Context, string, chatref.Reference, message.ConversationHistoryRequest) (message.ConversationHistoryPage, error)
}

type conversationSummary interface {
	ReadReferenceInstructions(string, string) ([]turn.Instruction, bool)
	RenderInstructions(i18n.Tag, []turn.Instruction, int, string) string
}

type conversationReader struct {
	conversationReads
	conversationSummary
}

type Bindings = executionapi.Bindings

// Assembly exposes the inputs passed to the session consumer by the product.
type Assembly struct {
	*registry.Host
	PageHarness *mount.PageHarness
	Bindings
}

func Assemble(t testing.TB, db *gorm.DB) Assembly {
	t.Helper()
	return AssembleWithNodeInputs(t, db, NodeInputs{})
}

// AssembleWithNodeInputs supplies single values and collections from node
// plugins that the isolated project fixture does not start.
func AssembleWithNodeInputs(t testing.TB, db *gorm.DB, inputs NodeInputs) Assembly {
	t.Helper()
	return assemble(t, db, capabilities{inputs: inputs})
}

func assemble(t testing.TB, db *gorm.DB, c capabilities) Assembly {
	t.Helper()
	h := registry.NewHost()
	out, runtime := projectOutputs(db, c)
	if err := loadFeatures(h, config.NewBootstrap(t.Context(), &config.Config{}), out, runtime); err != nil {
		t.Fatal(err)
	}
	runtime.features.Host = h
	return *runtime.features
}

// Runtime plugins can import their test clients (notably the MCP host).
// Supply their narrow interfaces here to avoid a circular dependency.
func (p runtimePlugins) bind(b Bindings) { p.features.Bindings = b }

type runtimePlugins struct {
	inputs   NodeInputs
	features *Assembly
}

type testProject struct {
	history conversationapi.ReferenceReader
	scopes  chatref.ReferenceScopes
}

// UseProject supplies a session owner to selected extensions in any profile.
func (n *NodeInputs) UseProject(project any) {
	n.applyDefaults("agent-loop.project", project)
}

func (testProject) CurrentConversationTurn(context.Context, string) (attachments.Turn, error) {
	return attachments.Turn{}, errors.New("conversation turn is not part of this test")
}
func (testProject) NotifySession(string)                {}
func (testProject) ArtifactChanged(string, string, int) {}
func (testProject) ArtifactWriteScope(context.Context, string, string) (attachments.Turn, error) {
	return attachments.Turn{}, context.Canceled
}

func (testProject) RepositoryAccess() hostingapi.RepositoryAccess {
	return hostingapi.NewRepositoryAccess(func([]gitref.SessionRepo) []hostingapi.GitCredential { return nil })
}
func (p testProject) ReferenceHistory() conversationapi.ReferenceReader { return p.history }

func (p testProject) ReferenceScopes() chatref.ReferenceScopes { return p.scopes }

type unavailableScopes struct{}

func (unavailableScopes) LaunchConversationScope(context.Context, string, string) (chatref.ReferenceScope, error) {
	return chatref.ReferenceScope{}, errors.New("project scope is not part of this test")
}

func (unavailableScopes) SessionReferenceScope(string, string) (chatref.ReferenceScope, error) {
	return chatref.ReferenceScope{}, errors.New("session scope is not part of this test")
}

// Searcher returns the picker of the installed reference module, if selected.
func (a Assembly) Searcher() chatref.ReferenceSearcher {
	search, _ := a.References.(chatref.ReferenceSearcher)
	return search
}

// Reader returns the installed handle-based reader, if selected.
func (a Assembly) Reader() chatref.AttachedReader {
	reader, _ := a.References.(chatref.AttachedReader)
	return reader
}

// UseAttachmentLookup supplies a live destination for reference tests.
func (n *NodeInputs) UseAttachmentLookup(lookup chatref.AttachmentLookup) {
	n.applyDefaults("agent-loop.attached-reference", lookup)
}

func projectOutputs(db *gorm.DB, c capabilities) (services, runtimePlugins) {
	if c.scopes == nil {
		c.scopes = unavailableScopes{}
	}
	if c.reads == nil {
		c.reads = unavailableHistory{}
	}
	if c.summary == nil {
		c.summary = unavailableHistory{}
	}
	records := conversation.NewRecords(db)
	var out services
	runtime := runtimePlugins{inputs: c.inputs, features: new(Assembly)}
	runtime.inputs.applyDefaults("http.page-harness", func(value mount.PageHarness) error {
		runtime.features.PageHarness = &value
		return nil
	})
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
	out.Projects.Repositories = repositories.New(db, nil, nil)
	out.Projects.LockSpace = projects.LockSpace
	out.Projects.Members = projects.ReadyMembers
	out.Conversation.FileDeliveryReplies = conversation.NewFileDeliveryReplies(db)
	out.Conversation.ArtifactPins = records
	out.Conversation.LockSession = records.LockSession
	out.Conversation.ArtifactSessions = records.ArtifactSessions
	// One substitute satisfies the narrow interfaces requested by the
	// installed reference sources. Explicit per-consumer inputs win.
	runtime.inputs.applyDefaults("sandbox.ssh-sessions", func() sshaccess.Sessions { return nil })
	runtime.inputs.applyDefaults("sandbox.manager", func() *gateway.Manager { return &gateway.Manager{} })
	runtime.inputs.applyDefaults("preview.desktop", func(previewapi.Desktop) (func(), error) { return func() {}, nil })
	runtime.inputs.UseAttachmentLookup(c.reads.LookupAttached)
	runtime.inputs.UseProject(testProject{history: conversationReader{c.reads, c.summary}, scopes: c.scopes})
	return out, runtime
}

// ReferenceUser is a service that uses the shared reference service.
type ReferenceUser interface {
	UseReferences(chatref.ReferenceService)
}

// UseReferences connects the test readers to a shared reference service.
func UseReferences(t testing.TB, db *gorm.DB, users ...ReferenceUser) Assembly {
	t.Helper()
	return useReferences(t, db, capabilities{}, users...)
}

// UseGitHub redirects the reference source to a test server at assembly time.
func UseGitHub(t testing.TB, db *gorm.DB, base string, client *http.Client, user ReferenceUser) Assembly {
	t.Helper()
	return useReferences(t, db, capabilities{endpoint: hostingapi.GitHubEndpoint{BaseURL: base, Client: client}}, user)
}

func useReferences(t testing.TB, db *gorm.DB, c capabilities, users ...ReferenceUser) Assembly {
	t.Helper()
	for _, user := range users {
		if r, ok := user.(chatref.ReferenceScopes); ok {
			c.scopes = r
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

// WithHistory binds the active transcript as the attachment lookup and
// conversation content reader without giving history the source registry.
func WithHistory(t testing.TB, db *gorm.DB, inputs NodeInputs, history conversationReads, users ...ReferenceUser) Assembly {
	t.Helper()
	return useReferences(t, db, capabilities{inputs: inputs, reads: history}, users...)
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

func (unavailableHistory) LookupAttached(context.Context, i18n.Tag, string, string) (chatref.Reference, error) {
	return chatref.Reference{}, conversationapi.ErrReferenceTargetNotFound
}

func (unavailableHistory) ReadConversationReference(context.Context, string, chatref.Reference, message.ConversationHistoryRequest) (message.ConversationHistoryPage, error) {
	return message.ConversationHistoryPage{}, errors.New("conversation history is not part of this test")
}

func (unavailableHistory) ReadReferenceInstructions(string, string) ([]turn.Instruction, bool) {
	return nil, false
}

func (unavailableHistory) RenderInstructions(i18n.Tag, []turn.Instruction, int, string) string {
	return ""
}

func (testProject) RequireTool(context.Context, string, string, string) error { return nil }
