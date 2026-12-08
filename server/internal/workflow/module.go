// Package workflow assembles the catalog and the launch-facing views.
package workflow

import (
	"context"
	"time"

	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"
	"github.com/cocofhu/grasp/internal/lang"
	projectapi "github.com/cocofhu/grasp/internal/project/api"
	"github.com/cocofhu/grasp/internal/workflow/api"
	"github.com/cocofhu/grasp/internal/workflow/internal/app"
	"github.com/cocofhu/grasp/internal/workflow/internal/store"
	workflowgraph "github.com/cocofhu/grasp/internal/workflowgraph/models"
	"gorm.io/gorm"
)

type Service = app.Service

func New(db *gorm.DB, projects projectapi.Existence, agents agentapi.Getter, validateNodes func(*workflowgraph.Graph) error) *Service {
	return app.New(store.New(db), projects, agents, validateNodes)
}

func LiftInputVariables(graph *workflowgraph.Graph) {
	app.LiftInputVariables(graph)
}

func ValidateImport(raw []byte, validateNodes func(*workflowgraph.Graph) error) (workflowgraph.ExportEnvelope, error) {
	return app.ValidateImport(raw, validateNodes)
}

func ValidateAgentProfiles(agents agentapi.Getter, graph workflowgraph.Graph) error {
	return app.ValidateAgentProfiles(agents, graph)
}

func SuggestCopyName(language lang.Tag, source string, existing []string) string {
	return app.SuggestCopyName(language, source, existing)
}

// LaunchCatalog reads the saved graph used when starting a workflow run.
type LaunchCatalog struct{ store *store.Store }

func NewLaunchCatalog(db *gorm.DB) LaunchCatalog { return LaunchCatalog{store: store.New(db)} }

func (c LaunchCatalog) Head(id string) (api.Definition, error) { return c.store.Head(id) }

func (c LaunchCatalog) Version(id string, version int) (api.Version, error) {
	return c.store.Version(id, version)
}

// TouchLastRun updates the workflow at the end of the original Run start transaction.
func (c LaunchCatalog) TouchLastRun(tx *gorm.DB, id string, at time.Time) error {
	return store.New(tx).TouchLastRun(id, at)
}

func NewProjectDefaultsCleaner(db *gorm.DB) api.ProjectDefaultsCleaner { return store.New(db) }

// ClearProjectDefaults clears repository references in the existing Project delete transaction.
func ClearProjectDefaults(tx *gorm.DB, id string) error {
	return store.New(tx).ClearProjectDefaults(context.Background(), id)
}
