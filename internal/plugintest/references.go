package plugintest

import (
	"context"
	"errors"
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/codehosting"
	hostingapi "github.com/cocofhu/grasp/internal/codehosting/api"
	"github.com/cocofhu/grasp/internal/conversationwire"
	artifactapi "github.com/cocofhu/grasp/internal/conversationwire/artifact/api"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/worktree/api/capture"
	"github.com/cocofhu/grasp/kernel/registry"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	conversation "github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
	projects "github.com/cocofhu/grasp/plugins/projects/workspaces"
)

// capabilities are the core services behind the plugin capability slots.
type capabilities struct {
	github  hostingapi.GitHubReferenceAccess
	reads   conversationReads
	summary conversationSummary
}

type conversationReads interface {
	ReadConversationReference(context.Context, string, conversationwire.Reference, conversationwire.ConversationHistoryRequest) (conversationwire.ConversationHistoryPage, error)
}

type conversationSummary interface {
	ConversationReferenceSummary(lang.Tag, conversationwire.Reference, int) string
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
	if c.github == nil {
		c.github = anonymousGitHub{}
	}
	if c.reads == nil {
		c.reads = unavailableHistory{}
	}
	if c.summary == nil {
		c.summary = unavailableHistory{}
	}
	h := registry.NewHost()
	for _, err := range []error{
		capture.Workspace.Provide(h, capture.Inputs{DB: db, LockSpace: projects.LockSpace}),
		artifactapi.Inputs.Provide(h, artifactapi.Storage{DB: db, LockSession: conversation.NewRecords(db).LockSession}),
		hostingapi.GitHubReferenceCapability.Provide(h, c.github),
		conversationapi.References.Provide(h, conversation.ReferenceIndex(conversation.NewRecords(db))),
		conversationapi.ReferenceHistory.Provide(h, conversationReader{c.reads, c.summary}),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := h.Load(Plugins()...); err != nil {
		t.Fatal(err)
	}
	return h
}

// ReferenceUser is a service that uses the shared reference service.
type ReferenceUser interface {
	UseReferences(conversationwire.ReferenceService)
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
	module := conversationwire.BindReferences(plugins)
	for _, user := range users {
		user.UseReferences(module)
	}
	return plugins
}

// References builds the reference service of the default plugin selection
// from db alone.
func References(t testing.TB, db *gorm.DB) conversationwire.ReferenceService {
	t.Helper()
	return conversationwire.BindReferences(Host(t, db))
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

func (anonymousGitHub) Token([]conversationwire.Repository, string, string) string { return "" }

// unavailableHistory stands in for services a test does not use.
type unavailableHistory struct{}

func (unavailableHistory) ReadConversationReference(context.Context, string, conversationwire.Reference, conversationwire.ConversationHistoryRequest) (conversationwire.ConversationHistoryPage, error) {
	return conversationwire.ConversationHistoryPage{}, errors.New("conversation history is not part of this test")
}

func (unavailableHistory) ConversationReferenceSummary(lang.Tag, conversationwire.Reference, int) string {
	return ""
}
