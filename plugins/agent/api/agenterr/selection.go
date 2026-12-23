// Package agenterr constructs Agent configuration and import errors.
package agenterr

import (
	"fmt"
	"net/http"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	agentcodes "github.com/cocofhu/grasp/plugins/agent/api/errcodes"
)

// NewAgentNotFound reports a missing catalog entry to session and handoff callers.
func NewAgentNotFound(name string) *apperr.Error {
	return apperr.New(http.StatusBadRequest, agentcodes.AgentNotFound, fmt.Sprintf("agent %q not found", name), map[string]any{"agent": name})
}

// NewModelNotInConfiguration reports a rejected model selection.
func NewModelNotInConfiguration() *apperr.Error {
	return apperr.New(http.StatusBadRequest, agentcodes.ModelNotInConfiguration, "model is not in the agent's model configuration", nil)
}

// NewModelUnavailable reports a rejected model selection.
func NewModelUnavailable() *apperr.Error {
	return apperr.New(http.StatusBadRequest, agentcodes.ModelUnavailable, "model is no longer available", nil)
}

// NewConfigurationUnavailable reports a rejected model selection.
func NewConfigurationUnavailable() *apperr.Error {
	return apperr.New(http.StatusBadRequest, agentcodes.ConfigurationUnavailable, "model group does not exist or is disabled", nil)
}

// NewReasoningEffortUnavailable reports a rejected model selection.
func NewReasoningEffortUnavailable() *apperr.Error {
	return apperr.New(http.StatusBadRequest, agentcodes.ReasoningEffortUnavailable, "model does not support this reasoning effort", nil)
}

// UnsupportedImportSchema describes a package with a version this server cannot import.
func UnsupportedImportSchema(version, supported int) *apperr.Error {
	return apperr.New(http.StatusBadRequest, agentcodes.ImportSchemaUnsupported, fmt.Sprintf("schemaVersion %d is not supported; only schemaVersion=%d is", version, supported),
		map[string]any{"version": version, "supported": supported})
}
