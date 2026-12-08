// Package api defines the HTTP-independent onboarding and team contracts.
package api

import (
	"errors"

	"github.com/cocofhu/grasp/internal/repository"
	workflowapi "github.com/cocofhu/grasp/internal/workflow/api"
)

var (
	// ErrOnboardingModelRequired is returned when no saved model configuration is selected.
	ErrOnboardingModelRequired = errors.New("modelConfigurationId is required")
	// ErrBaselineReposRequired is returned when no non-empty repository URL is submitted.
	ErrBaselineReposRequired = errors.New("at least one repository is required")
	// ErrOnboardingInvalidTeam is returned when the chosen templates are unknown,
	// duplicated, miss a required template, or use a name other than the
	// language's canonical Agent name.
	ErrOnboardingInvalidTeam = errors.New("invalid onboarding team")
	// ErrOnboardingAgentsIncomplete is returned when neither canonical quartet
	// exists, so a baseline workflow must not be created.
	ErrOnboardingAgentsIncomplete = errors.New("onboarding agents incomplete")
)

// OnboardingBootstrapRequest is the body for POST .../bootstrap-onboarding.
type OnboardingBootstrapRequest struct {
	ModelConfigurationID  string   `json:"modelConfigurationId"`
	ModelConfigurationIDs []string `json:"modelConfigurationIds,omitempty"`
	// Language is the wizard's UI language (zh-CN | en); it names the default
	// workflow and its start/end nodes. Empty means Chinese.
	Language string `json:"language,omitempty"`
	Region   string `json:"region,omitempty"`
	// RepoURL, when set, becomes a repository bound to the default workflow,
	// with its own credential and commit author.
	RepoURL          string `json:"repoUrl,omitempty"`
	RepoBranch       string `json:"repoBranch,omitempty"`
	RepoCredentialID string `json:"repoCredentialId,omitempty"`
	CommitName       string `json:"commitName,omitempty"`
	CommitEmail      string `json:"commitEmail,omitempty"`
	// Agents picks the built-in templates to create. Empty = all four templates
	// with the canonical names for Language. Every template is required, and a
	// non-empty name must equal that language's canonical name.
	Agents []OnboardingAgentChoice `json:"agents,omitempty"`
}

// OnboardingAgentChoice chooses a role and optionally a different saved model.
type OnboardingAgentChoice struct {
	TemplateID string `json:"templateId"`
	// Name must be empty or the canonical name for the wizard language.
	Name                  string   `json:"name,omitempty"`
	ModelConfigurationID  string   `json:"modelConfigurationId,omitempty"`
	ModelConfigurationIDs []string `json:"modelConfigurationIds,omitempty"`
}

// OnboardingBootstrapResult is returned after a successful (idempotent) bootstrap.
type OnboardingBootstrapResult struct {
	AgentIDs         []string `json:"agentIds"`
	SoloAgentID      string   `json:"soloAgentId"`
	SoloLanguageKept bool     `json:"soloLanguageKept,omitempty"`
	WorkflowID       string   `json:"workflowId"`
	Published        bool     `json:"published"`
}

// CreateBaselineWorkflowRequest is the body for POST /api/workflows/from-baseline.
// Repos are the repositories bound to the new workflow.
type CreateBaselineWorkflowRequest struct {
	Name  string                  `json:"name"`
	Repos []repository.RepoChoice `json:"repos"`
}

// Onboarding configures the built-in Agents and creates baseline workflows.
type Onboarding interface {
	Bootstrap(OnboardingBootstrapRequest) (OnboardingBootstrapResult, error)
	CreateFromBaseline(CreateBaselineWorkflowRequest) (workflowapi.Definition, error)
}
