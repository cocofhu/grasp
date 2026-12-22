package session

import (
	"net/http"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/lang"
	sandboxops "github.com/cocofhu/grasp/plugins/sandbox/manager"
)

func sandboxLimit(lim sandboxops.ErrSandboxLimit) error {
	return apperr.Wrap(lim, http.StatusConflict, apperr.SandboxLimit, lim.Text(lang.EN),
		map[string]any{"max": lim.Max})
}
