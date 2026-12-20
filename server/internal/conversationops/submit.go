package conversationops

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
	Status    models.ConversationStatus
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

// SessionClosed reports a command addressed to a closed session.
func SessionClosed() error {
	return apperr.New(http.StatusConflict, apperr.SessionClosed, "session is closed; restart it first", nil)
}

// CheckSessionStatus rejects inactive sessions before agent selection or submission.
func CheckSessionStatus(status models.ConversationStatus) error {
	if status == models.ConversationStatusClosed {
		return SessionClosed()
	}
	if status == models.ConversationStatusError {
		return apperr.New(http.StatusConflict, apperr.SessionError, "sandbox is unavailable; restart the session", nil)
	}
	if status == models.ConversationStatusClosing {
		return apperr.New(http.StatusConflict, apperr.SessionBusy, "session is closing", nil)
	}
	return nil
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
	if err := CheckSessionStatus(target.Status); err != nil {
		return 0, err
	}
	turn.Annotations = models.NormalizePreviewPicks(turn.Annotations, 8)
	if strings.TrimSpace(turn.Text) == "" && len(turn.Images) == 0 && len(turn.References) == 0 && len(turn.Annotations) == 0 && len(inputs) == 0 {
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
