package services

import (
	"fmt"
	"net/http"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/lang"
)

// SoloError is the API error used by the Solo service.
type SoloError = apperr.Error

func soloErr(status int, code apperr.Code, format string, args ...any) error {
	return apperr.New(status, code, fmt.Sprintf(format, args...), nil)
}

func soloErrParams(status int, code apperr.Code, format string, params map[string]any, args ...any) error {
	return apperr.New(status, code, fmt.Sprintf(format, args...), params)
}

// soloWrap keeps err matchable with errors.Is behind a coded API error.
func soloWrap(err error, status int, code apperr.Code, msg string, params map[string]any) error {
	return apperr.Wrap(err, status, code, msg, params)
}

func agentNotFound(name string) error {
	return soloErrParams(http.StatusBadRequest, apperr.AgentNotFound, "agent %q not found", map[string]any{"agent": name}, name)
}

func sessionClosed() error {
	return soloErr(http.StatusConflict, apperr.SessionClosed, "session is closed; restart it first")
}

func modelNotInConfiguration() error {
	return apperr.NewModelNotInConfiguration()
}

func modelUnavailable() error {
	return apperr.NewModelUnavailable()
}

func configurationUnavailable() error {
	return apperr.NewConfigurationUnavailable()
}

func reasoningEffortUnavailable() error {
	return apperr.NewReasoningEffortUnavailable()
}

func sandboxLimit(lim ErrSandboxLimit) error {
	return soloWrap(lim, http.StatusConflict, apperr.SandboxLimit, lim.Text(lang.EN),
		map[string]any{"max": lim.Max})
}
