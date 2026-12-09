package plugintest

import (
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/artifact"
	artifactapi "github.com/cocofhu/grasp/internal/artifact/api"
	"github.com/cocofhu/grasp/internal/codehosting"
	hostingapi "github.com/cocofhu/grasp/internal/codehosting/api"
	"github.com/cocofhu/grasp/internal/conversationwire"
	"github.com/cocofhu/grasp/internal/plugin"
	refapi "github.com/cocofhu/grasp/internal/reference/api"
)

// Host provides the core capabilities from db, as the composition root does,
// and loads the default plugin selection. GitHub references read anonymously.
func Host(t testing.TB, db *gorm.DB) *plugin.Host {
	t.Helper()
	return host(t, db, anonymousGitHub{})
}

func host(t testing.TB, db *gorm.DB, github hostingapi.GitHubReferenceAccess) *plugin.Host {
	t.Helper()
	h := plugin.NewHost()
	if err := artifactapi.References.Provide(h, artifact.References(db)); err != nil {
		t.Fatal(err)
	}
	if err := hostingapi.GitHubReferenceCapability.Provide(h, github); err != nil {
		t.Fatal(err)
	}
	if err := h.Load(Plugins()...); err != nil {
		t.Fatal(err)
	}
	return h
}

// ReferenceOwner is a service that supplies reference operations and uses the
// shared reference service.
type ReferenceOwner interface {
	ReferenceBindings() refapi.Bindings
	UseReferences(refapi.Module)
}

// GitHubOwner supplies the GitHub capability, as the Solo service does with
// its sandbox credentials and test API.
type GitHubOwner interface {
	GitHubReferences() hostingapi.GitHubReferenceAccess
}

// UseReferences gives the owners one reference service built from all of
// their operations, as the composition root does. An owner that is also a
// GitHubOwner supplies the GitHub capability.
func UseReferences(t testing.TB, db *gorm.DB, owners ...ReferenceOwner) {
	t.Helper()
	parts := make([]refapi.Bindings, len(owners))
	var github hostingapi.GitHubReferenceAccess = anonymousGitHub{}
	for i, owner := range owners {
		parts[i] = owner.ReferenceBindings()
		if g, ok := owner.(GitHubOwner); ok {
			github = g.GitHubReferences()
		}
	}
	module := references(t, db, github, parts...)
	for _, owner := range owners {
		owner.UseReferences(module)
	}
}

// References builds the reference service of the default plugin selection
// from the operations supplied by the services under test.
func References(t testing.TB, db *gorm.DB, owners ...refapi.Bindings) refapi.Module {
	t.Helper()
	return references(t, db, anonymousGitHub{}, owners...)
}

func references(t testing.TB, db *gorm.DB, github hostingapi.GitHubReferenceAccess, owners ...refapi.Bindings) refapi.Module {
	t.Helper()
	bindings, err := refapi.MergeBindings(owners...)
	if err != nil {
		t.Fatal(err)
	}
	return refapi.Bind(host(t, db, github), bindings)
}

// Requires skips the test when the named plugin is not in this build's selection.
func Requires(t testing.TB, name string) {
	t.Helper()
	for _, p := range Plugins() {
		if p.Name() == name {
			return
		}
	}
	t.Skipf("plugin %s is not selected in this build", name)
}

// anonymousGitHub reads public GitHub without credentials.
type anonymousGitHub struct{}

func (anonymousGitHub) References() hostingapi.GitHubReferences {
	return codehosting.NewPublicGitHubReferences()
}

func (anonymousGitHub) Token([]conversationwire.Repository, string, string) string { return "" }
