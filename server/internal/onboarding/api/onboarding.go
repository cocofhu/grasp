// Package api defines the HTTP-independent onboarding contract.
package api

import "errors"

// ErrOnboardingModelRequired is returned when no saved model configuration is selected.
var ErrOnboardingModelRequired = errors.New("modelConfigurationId is required")

// OnboardingBootstrapRequest is the body for POST .../bootstrap-onboarding.
type OnboardingBootstrapRequest struct {
	ModelConfigurationID  string   `json:"modelConfigurationId"`
	ModelConfigurationIDs []string `json:"modelConfigurationIds,omitempty"`
	// Language selects the default Assistant instructions.
	Language string `json:"language,omitempty"`
	Region   string `json:"region,omitempty"`
}

// OnboardingBootstrapResult is returned after a successful (idempotent) bootstrap.
type OnboardingBootstrapResult struct {
	DefaultAgentID           string `json:"defaultAgentId"`
	DefaultAgentLanguageKept bool   `json:"defaultAgentLanguageKept,omitempty"`
}

type Onboarding interface {
	Bootstrap(OnboardingBootstrapRequest) (OnboardingBootstrapResult, error)
}
