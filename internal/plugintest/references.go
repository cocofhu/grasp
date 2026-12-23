package plugintest

import (
	"context"
	"errors"
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/kernel/registry"
	hostingapi "github.com/cocofhu/grasp/plugins/code-hosting/api"
	"github.com/cocofhu/grasp/plugins/code-hosting/api/gitref"
	codehosting "github.com/cocofhu/grasp/plugins/code-hosting/hosts"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	conversation "github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
	projects "github.com/cocofhu/grasp/plugins/projects/workspaces"
	changesapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/changes"
)

// capabilities are the core services behind the plugin feature outputs.
type capabilities struct {
	github  hostingapi.GitHubReferenceAccess
	reads   conversationReads
	summary conversationSummary
}

type conversationReads interface {
	ReadConversationReference(context.Context, string, chatref.Reference, message.ConversationHistoryRequest) (message.ConversationHistoryPage, error)
}

type conversationSummary interface {
	ConversationReferenceSummary(lang.Tag, chatref.Reference, int) string
}

type conversationReader struct {
	conversationReads
	conversationSummary
}

// Host provides the core capabilities from db, as the composition root does,
// and loads the default plugin selection. GitHub references read anonymously;
// referenced sessions cannot be read or summarized.
func Host(t testing.TB, db *gorm.DB) *registry.Host {
	t.Helper()
	return host(t, db, capabilities{})
}

func host(t testing.TB, db *gorm.DB, c capabilities) *registry.Host {
	t.Helper()
	h := registry.NewHost()
	out, runtime := projectOutputs(db, c)
	if err := loadFeatures(h, config.NewBootstrap(t.Context(), &config.Config{}), out, runtime); err != nil {
		t.Fatal(err)
	}
	return h
}

// Tests supply only the earlier outputs needed by features. Importing every
// service or runtime plugin here would create cycles in their own tests.
type services struct {
	Storage struct {
		DB           *gorm.DB
		MaxFileBytes int64
	}
	Projects struct {
		LockSpace func(*gorm.DB, string) error
		Members   func(*gorm.DB, string) ([]changesapi.Repo, error)
	}
	Conversation struct {
		LockSession   func(context.Context, string) error
		Conversations conversationapi.ReferenceIndex
	}
}

type runtimePlugins struct {
	AgentLoop struct {
		GitHub  hostingapi.GitHubReferenceAccess
		History conversationapi.ReferenceReader
	}
}

func projectOutputs(db *gorm.DB, c capabilities) (services, runtimePlugins) {
	if c.github == nil {
		c.github = anonymousGitHub{}
	}
	if c.reads == nil {
		c.reads = unavailableHistory{}
	}
	if c.summary == nil {
		c.summary = unavailableHistory{}
	}
	records := conversation.NewRecords(db)
	var out services
	var runtime runtimePlugins
	out.Storage.DB = db
	out.Projects.LockSpace = projects.LockSpace
	out.Projects.Members = projects.ReadyMembers
	out.Conversation.LockSession = records.LockSession
	out.Conversation.Conversations = conversation.ReferenceIndex(records)
	runtime.AgentLoop.GitHub = c.github
	runtime.AgentLoop.History = conversationReader{c.reads, c.summary}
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
// returned host carries the plugin routes that serve the same service.
func UseReferences(t testing.TB, db *gorm.DB, users ...ReferenceUser) *registry.Host {
	t.Helper()
	var c capabilities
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
	plugins := host(t, db, c)
	module := chatref.BindReferences(plugins)
	for _, user := range users {
		user.UseReferences(module)
	}
	return plugins
}

// References builds the reference service of the default plugin selection
// from db alone.
func References(t testing.TB, db *gorm.DB) chatref.ReferenceService {
	t.Helper()
	return chatref.BindReferences(Host(t, db))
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

// anonymousGitHub reads public GitHub without credentials.
type anonymousGitHub struct{}

func (anonymousGitHub) References() hostingapi.GitHubReferences {
	return codehosting.NewPublicGitHubReferences()
}

func (anonymousGitHub) Token([]gitref.SessionRepo, string, string) string { return "" }

// unavailableHistory stands in for services a test does not use.
type unavailableHistory struct{}

func (unavailableHistory) ReadConversationReference(context.Context, string, chatref.Reference, message.ConversationHistoryRequest) (message.ConversationHistoryPage, error) {
	return message.ConversationHistoryPage{}, errors.New("conversation history is not part of this test")
}

func (unavailableHistory) ConversationReferenceSummary(lang.Tag, chatref.Reference, int) string {
	return ""
}
