// Package featurewire describes the boundary between the running project
// services and the selected features. Both the server and tests use this boundary.
package featurewire

import (
	"context"

	"gorm.io/gorm"

	hostingapi "github.com/cocofhu/grasp/internal/codehosting/api"
	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/internal/conversationwire"
	artifactapi "github.com/cocofhu/grasp/internal/conversationwire/artifact/api"
	changesapi "github.com/cocofhu/grasp/internal/worktree/api"
	"github.com/cocofhu/grasp/internal/worktree/api/capture"
	"github.com/cocofhu/grasp/kernel/registry"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	projects "github.com/cocofhu/grasp/plugins/projects/workspaces"
	projectapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api"
)

// Bootstrap contains host inputs available before project services exist.
// Plugin-private settings are decoded separately through registry.Env.
type Bootstrap struct {
	Context       context.Context
	Config        *config.Config
	CurrentConfig func() *config.Config
}

func NewBootstrap(ctx context.Context, cfg *config.Config) Bootstrap {
	return Bootstrap{Context: ctx, Config: cfg, CurrentConfig: config.GetConfig}
}

// Outputs are available after the project services have been assembled.
// The generator binds only the fields requested by the selected features.
type Outputs struct {
	DB            *gorm.DB
	MaxFileBytes  int64                                             `cap:"storage.max-file-bytes"`
	LockSession   func(context.Context, string) error               `cap:"conversation.lock-session"`
	LockSpace     func(*gorm.DB, string) error                      `cap:"projects.lock-space"`
	Members       func(*gorm.DB, string) ([]changesapi.Repo, error) `cap:"projects.members"`
	GitHub        hostingapi.GitHubReferenceAccess
	Conversations conversationapi.ReferenceIndex
	History       conversationapi.ReferenceReader
}

// Inputs are the selected features used by existing host consumers. Optional
// fields stay nil when a product excludes the corresponding feature.
type Inputs struct {
	Artifacts  *artifactapi.Capabilities         `optional:"true"`
	Changes    *capture.Hooks                    `optional:"true"`
	References conversationwire.ReferenceService `optional:"true"`
}

// Connect publishes the host-facing slots only after all registrations succeed.
func Connect(host *registry.Host, in Inputs) error {
	if in.Artifacts != nil {
		if err := artifactapi.Provider.Provide(host, *in.Artifacts); err != nil {
			return err
		}
	}
	if in.Changes != nil {
		if err := capture.Observers.Provide(host, *in.Changes); err != nil {
			return err
		}
	}
	if in.References != nil {
		return conversationwire.ReferenceProvider.Provide(host, in.References)
	}
	return nil
}

// WorkspaceChangeMembers supplies current membership even for an older chat.
func WorkspaceChangeMembers(db *gorm.DB, id string) ([]changesapi.Repo, error) {
	members, err := projects.ChangeMembers(db, id)
	if err != nil {
		return nil, err
	}
	return readyRepos(members), nil
}

func readyRepos(members []projectapi.Repo) []changesapi.Repo {
	repos := make([]changesapi.Repo, 0, len(members))
	for _, r := range members {
		if r.Ready {
			repos = append(repos, changesapi.Repo{Name: r.Name, RepoDirName: r.RepoDirName, BaseSHA: r.BaseSHA})
		}
	}
	return repos
}
