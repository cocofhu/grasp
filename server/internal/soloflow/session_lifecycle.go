package soloflow

import (
	"context"
	"errors"
	"net/http"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/sandboxgw"
)

// SessionTarget is the owned record used by a Solo lifecycle operation.
type SessionTarget struct {
	Status    models.SoloStatus
	SandboxID uint
}

// WakeSession resumes the same resident, retaining its original recovery errors.
func WakeSession(ctx context.Context, target SessionTarget, wake func(context.Context, uint) error, failureText func(error) string) error {
	if target.Status != models.SoloStatusRunning || target.SandboxID == 0 {
		return sessionNotRunning()
	}
	if wake == nil {
		return errors.New("solo unavailable")
	}
	if err := wake(ctx, target.SandboxID); err != nil {
		if errors.Is(err, sandboxgw.ErrPausePending) {
			return apperr.Wrap(err, http.StatusServiceUnavailable, apperr.PausePending, "sandbox is saving a snapshot; retry shortly", nil)
		}
		var coded *apperr.Error
		if errors.As(err, &coded) {
			return err
		}
		reason := failureText(err)
		return apperr.Wrap(err, http.StatusBadGateway, apperr.WakeFailed, "environment wake failed: "+reason,
			map[string]any{"reason": reason})
	}
	return nil
}

func sessionNotRunning() error {
	return apperr.New(http.StatusConflict, apperr.SessionNotRunning, "session is not running", nil)
}
