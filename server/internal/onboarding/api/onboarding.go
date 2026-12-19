// Package api defines the HTTP-independent onboarding and team contracts.
package api

import (
	"errors"
)

var (
	// ErrOnboardingModelRequired is returned when no saved model configuration is selected.
	ErrOnboardingModelRequired = errors.New("modelConfigurationId is required")
	// ErrOnboardingInvalidTeam is returned when the chosen templates are unknown,
	// duplicated, miss a required template, or use a name other than the
	// language's canonical Agent name.
	ErrOnboardingInvalidTeam = errors.New("invalid onboarding team")
)

// OnboardingBootstrapRequest is the body for POST .../bootstrap-onboarding.
type OnboardingBootstrapRequest struct {
	ModelConfigurationID  string   `json:"modelConfigurationId"`
	ModelConfigurationIDs []string `json:"modelConfigurationIds,omitempty"`
	// Language selects the built-in Agent names and instructions.
	Language string `json:"language,omitempty"`
	Region   string `json:"region,omitempty"`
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
	AgentIDs                 []string `json:"agentIds"`
	DefaultAgentID           string   `json:"defaultAgentId"`
	DefaultAgentLanguageKept bool     `json:"defaultAgentLanguageKept,omitempty"`
}

type Onboarding interface {
	Bootstrap(OnboardingBootstrapRequest) (OnboardingBootstrapResult, error)
}
