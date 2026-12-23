package resident

import (
	"net/http"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/prompts"
	sandboxmsg "github.com/cocofhu/grasp/plugins/sandbox/messages"
)

// Sandbox errors reach the API and are also stored as the failure of a turn
// or a session, so each renders in the language of whoever reads it.
var errSandboxNotReady = prompts.APIError(http.StatusServiceUnavailable, sandboxmsg.ErrorsSandboxNotReady, nil)

func errSandboxNotRunning(status string) *apperr.Error {
	return prompts.APIError(http.StatusConflict, sandboxmsg.ErrorsSandboxNotRunning, prompts.Args{"Status": status})
}

func errSSHNoAccess(id uint) *apperr.Error {
	return prompts.APIError(http.StatusNotFound, sandboxmsg.ErrorsSandboxNotFound, prompts.Args{"Sandbox": id})
}
