package resident

import (
	"net/http"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/prompts"
)

// Sandbox errors reach the API and are also stored as the failure of a turn
// or a session, so each renders in the language of whoever reads it.
var (
	errNoModelConfiguration = prompts.APIError(http.StatusBadRequest, prompts.ErrorsAgentModelConfigurationInvalid, nil)
	errStaleModelBinding    = prompts.APIError(http.StatusConflict, prompts.ErrorsBindingsStaleModel, nil)
	errStaleRepoBinding     = prompts.APIError(http.StatusConflict, prompts.ErrorsBindingsStaleRepo, nil)
	errSandboxSwitching     = prompts.APIError(http.StatusConflict, prompts.ErrorsSandboxSwitching, nil)
	errSandboxNotReady      = prompts.APIError(http.StatusServiceUnavailable, prompts.ErrorsSandboxNotReady, nil)
	errSoloClosed           = prompts.APIError(http.StatusConflict, prompts.ErrorsSessionClosed, nil)
	errSoloStopped          = prompts.APIError(http.StatusConflict, prompts.ErrorsSessionStopped, nil)
)

func errSandboxNotRunning(status string) *apperr.Error {
	return prompts.APIError(http.StatusConflict, prompts.ErrorsSandboxNotRunning, prompts.Args{"Status": status})
}

func errSSHNoAccess(id uint) *apperr.Error {
	return prompts.APIError(http.StatusNotFound, prompts.ErrorsSandboxNotFound, prompts.Args{"Sandbox": id})
}
