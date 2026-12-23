package session

import (
	"net/http"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/kernel/i18n"
	sandboxcodes "github.com/cocofhu/grasp/plugins/sandbox/api/errcodes"
	sandboxops "github.com/cocofhu/grasp/plugins/sandbox/manager"
)

func sandboxLimit(lim sandboxops.ErrSandboxLimit) error {
	return apperr.Wrap(lim, http.StatusConflict, sandboxcodes.SandboxLimit, lim.Text(i18n.EN),
		map[string]any{"max": lim.Max})
}
