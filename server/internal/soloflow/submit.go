package soloflow

import (
	"context"
	"net/http"
	"strings"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/models"
	refapi "github.com/cocofhu/grasp/internal/reference/api"
)

// SubmitTarget is the existing session selection used before a turn is queued.
type SubmitTarget struct {
	ID        string
	SandboxID uint
	Status    models.SoloStatus
	AgentName string
}

// Submitter validates a turn and submits it to the session's existing FIFO.
type Submitter struct {
	LockResident      func(context.Context, uint) (func(), error)
	Reload            func() (SubmitTarget, error)
	PrepareCommand    func(string, *Turn, bool) error
	PrepareReferences func(context.Context, []refapi.ReferenceInput) ([]models.MessageReference, error)
	Enqueue           func(string, *Turn) (int, error)
}

// Send checks the current owned session and returns the pending count at admission.
func (s Submitter) Send(target SubmitTarget, turn *Turn, inputs []refapi.ReferenceInput) (int, error) {
	if s.LockResident != nil && target.SandboxID != 0 {
		unlock, err := s.LockResident(context.Background(), target.SandboxID)
		if err != nil {
			return 0, err
		}
		defer unlock()
		target, err = s.Reload()
		if err != nil {
			return 0, err
		}
	}
	if target.Status == models.SoloStatusClosed {
		return 0, apperr.New(http.StatusConflict, apperr.SessionClosed, "session is closed; restart it first", nil)
	}
	if target.Status == models.SoloStatusError {
		return 0, apperr.New(http.StatusConflict, apperr.SessionError, "sandbox is unavailable; restart the session", nil)
	}
	if target.Status == models.SoloStatusStopped || target.Status == models.SoloStatusStopping {
		return 0, apperr.New(http.StatusConflict, apperr.SessionStopped, "session is stopped; resume it first", nil)
	}
	turn.Text = strings.TrimSpace(turn.Text)
	turn.Annotations = models.NormalizePreviewPicks(turn.Annotations, 8)
	if turn.Text == "" && len(turn.Images) == 0 && len(turn.References) == 0 && len(turn.Annotations) == 0 && len(inputs) == 0 {
		return 0, apperr.New(http.StatusBadRequest, apperr.ContentRequired, "message is empty", nil)
	}
	if err := s.PrepareCommand(target.AgentName, turn, len(inputs) > 0); err != nil {
		return 0, err
	}
	if len(inputs) > 0 {
		references, err := s.PrepareReferences(context.Background(), inputs)
		if err != nil {
			return 0, err
		}
		turn.References = references
	}
	return s.Enqueue(target.ID, turn)
}
