package apperr

import (
	"fmt"
	"net/http"
)

// NewAgentNotFound reports a missing catalog entry to session and handoff callers.
func NewAgentNotFound(name string) *Error {
	return New(http.StatusBadRequest, AgentNotFound, fmt.Sprintf("agent %q not found", name), map[string]any{"agent": name})
}

// NewModelNotInConfiguration reports a rejected model selection.
func NewModelNotInConfiguration() *Error {
	return New(http.StatusBadRequest, ModelNotInConfiguration, "model is not in the agent's model configuration", nil)
}

// NewModelUnavailable reports a rejected model selection.
func NewModelUnavailable() *Error {
	return New(http.StatusBadRequest, ModelUnavailable, "model is no longer available", nil)
}

// NewConfigurationUnavailable reports a rejected model selection.
func NewConfigurationUnavailable() *Error {
	return New(http.StatusBadRequest, ConfigurationUnavailable, "model group does not exist or is disabled", nil)
}

// NewReasoningEffortUnavailable reports a rejected model selection.
func NewReasoningEffortUnavailable() *Error {
	return New(http.StatusBadRequest, ReasoningEffortUnavailable, "model does not support this reasoning effort", nil)
}
