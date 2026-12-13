package soloflow

import (
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	projectapi "github.com/cocofhu/grasp/internal/project/api"
)

// SoloSandboxOptions configures OpenSoloSandbox.
type SoloSandboxOptions struct {
	Profile   string
	SessionID string
	RunID     string
	Restart   int
	Language  lang.Tag // SoloSession's frozen Agent language.
	// Repos is the frozen snapshot, in clone order. Empty starts an empty workspace.
	Repos []models.SessionRepo
	// Project and Branch remain for callers that still open a single repository.
	Project                *projectapi.Project
	Branch                 string
	InitialModelID         string
	InitialConfigurationID string
	ReasoningEffort        string
	ServiceTier            string
	// BeforeStart binds the newly admitted resident before any startup callbacks can run.
	BeforeStart func(sandboxID uint) error
	OnEnv       func(sources map[string]string)
	OnReady     func(sandboxID uint)
	OnFail      func(sandboxID uint, err error)
}
