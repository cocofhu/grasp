package resident

import (
	"net/http"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/prompts"
)

// Sandbox errors reach the API and are also stored as the failure of a turn
// or a session, so each renders in the language of whoever reads it.
var errSandboxNotReady = prompts.APIError(http.StatusServiceUnavailable, prompts.ErrorsSandboxNotReady, nil)

func errSandboxNotRunning(status string) *apperr.Error {
	return prompts.APIError(http.StatusConflict, prompts.ErrorsSandboxNotRunning, prompts.Args{"Status": status})
}

func errSSHNoAccess(id uint) *apperr.Error {
	return prompts.APIError(http.StatusNotFound, prompts.ErrorsSandboxNotFound, prompts.Args{"Sandbox": id})
}
