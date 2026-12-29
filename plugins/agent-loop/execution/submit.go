package conversationops

import (
	"context"
	"net/http"
	"strings"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	agentloopcodes "github.com/cocofhu/grasp/plugins/agent-loop/api/errcodes"
	conversationcodes "github.com/cocofhu/grasp/plugins/conversation/api/errcodes"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
)

// SubmitTarget is the existing session selection used before a turn is queued.
type SubmitTarget struct {
	ID        string
	SandboxID uint
	Status    sessionstate.Status
	AgentName string
}

// Submitter validates a turn and submits it to the session's existing FIFO.
type Submitter struct {
	Reload            func() (SubmitTarget, error)
	PrepareCommand    func(string, *Turn, bool) error
	PrepareReferences func(context.Context, []chatref.ReferenceInput) ([]chatref.Reference, error)
	Enqueue           func(string, *Turn) (int, error)
}

// SessionClosed reports a command addressed to a closed session.
func SessionClosed() error {
	return apperr.New(http.StatusConflict, conversationcodes.SessionClosed, "session is closed; restart it first", nil)
}

// CheckSessionStatus rejects inactive sessions before agent selection or submission.
func CheckSessionStatus(status sessionstate.Status) error {
	if status == sessionstate.Closed {
		return SessionClosed()
	}
	if status == sessionstate.Error {
		return apperr.New(http.StatusConflict, conversationcodes.SessionError, "sandbox is unavailable; restart the session", nil)
	}
	if status == sessionstate.Closing {
		return apperr.New(http.StatusConflict, conversationcodes.SessionBusy, "session is closing", map[string]any{"reason": "closing"})
	}
	return nil
}

// Send checks the current owned session and returns the pending count at admission.
func (s Submitter) Send(target SubmitTarget, turn *Turn, inputs []chatref.ReferenceInput) (int, error) {
	if s.Reload != nil && target.SandboxID != 0 {
		var err error
		target, err = s.Reload()
		if err != nil {
			return 0, err
		}
	}
	if err := CheckSessionStatus(target.Status); err != nil {
		return 0, err
	}
	turn.Annotations = message.NormalizePreviewPicks(turn.Annotations, 8)
	if strings.TrimSpace(turn.Text) == "" && len(turn.Images) == 0 && len(turn.References) == 0 && len(turn.Annotations) == 0 && len(inputs) == 0 {
		return 0, apperr.New(http.StatusBadRequest, agentloopcodes.ContentRequired, "message is empty", nil)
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
