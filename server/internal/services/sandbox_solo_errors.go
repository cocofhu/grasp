package services

import (
	"net/http"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/sandboxops"
)

func sandboxLimit(lim sandboxops.ErrSandboxLimit) error {
	return apperr.Wrap(lim, http.StatusConflict, apperr.SandboxLimit, lim.Text(lang.EN),
		map[string]any{"max": lim.Max})
}
