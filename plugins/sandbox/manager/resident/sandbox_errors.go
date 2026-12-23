package resident

import (
	"net/http"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/kernel/i18n"
	sandboxmsg "github.com/cocofhu/grasp/plugins/sandbox/messages"
)

// Sandbox errors reach the API and are also stored as the failure of a turn
// or a session, so each renders in the language of whoever reads it.
var errSandboxNotReady = apperr.APIError(http.StatusServiceUnavailable, sandboxmsg.ErrorsSandboxNotReady, nil)

func errSandboxNotRunning(status string) *apperr.Error {
	return apperr.APIError(http.StatusConflict, sandboxmsg.ErrorsSandboxNotRunning, i18n.Args{"Status": status})
}

func errSSHNoAccess(id uint) *apperr.Error {
	return apperr.APIError(http.StatusNotFound, sandboxmsg.ErrorsSandboxNotFound, i18n.Args{"Sandbox": id})
}
