package session

import (
	"context"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/prompts"
	agentloopmsg "github.com/cocofhu/grasp/plugins/agent-loop/messages"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

// applyStartup orders both callback and reconciliation with a project retry.
func (s *Service) applyStartup(row *conversationapi.Session, sb *sandboxrecord.Resident) bool {
	if row.SandboxID != sb.ID {
		return false
	}
	status, message := sessionstate.Running, ""
	switch sb.Status {
	case sandboxstate.SandboxStatusRunning:
	case sandboxstate.SandboxStatusError:
		status, message = sessionstate.Error, sb.Error
	default:
		return false
	}
	var changed bool
	err := s.db.Transaction(func(tx *gorm.DB) error {
		ctx := database.WithTx(context.Background(), tx)
		if err := s.residentRecords.LockStartup(ctx, sb); err != nil {
			return err
		}
		var err error
		changed, err = s.CompleteStartup(ctx, row, status, message)
		return err
	})
	return err == nil && changed
}

func (s *Service) onSandboxRecovered(sandboxID uint) {
	sb, err := s.sbx.Get(sandboxID)
	if err != nil || (sb.Status != sandboxstate.SandboxStatusRunning && sb.Status != sandboxstate.SandboxStatusError) {
		return
	}
	rows := s.SessionsWithResidentStatus(sandboxID, sessionstate.Starting)
	for _, row := range rows {
		if s.applyStartup(&row, sb) {
			s.publishStatus(row.ID)
		}
	}
	if sb.Status != sandboxstate.SandboxStatusRunning {
		return
	}
	if s.setSandboxPaused(sandboxID, false) {
		s.publishRunningStatus(sandboxID)
	}
	s.retryDeferredRestores(sandboxID)
}

// onSandboxPaused tells open pages once that a running resident was paused by
// the provider; the next recovery clears the mark and publishes again.
func (s *Service) onSandboxPaused(sandboxID uint) {
	if !s.setSandboxPaused(sandboxID, true) {
		return
	}
	rows := s.SessionsWithResidentStatus(sandboxID, sessionstate.Running)
	for _, row := range rows {
		s.publishStatus(row.ID)
	}
}

// setSandboxPaused records the paused mark and reports whether it changed.
func (s *Service) setSandboxPaused(sandboxID uint, paused bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pausedSandboxes == nil {
		s.pausedSandboxes = map[uint]bool{}
	}
	if s.pausedSandboxes[sandboxID] == paused {
		return false
	}
	if paused {
		s.pausedSandboxes[sandboxID] = true
	} else {
		delete(s.pausedSandboxes, sandboxID)
	}
	return true
}

func (s *Service) publishRunningStatus(sandboxID uint) {
	rows := s.SessionsWithResidentStatus(sandboxID, sessionstate.Running)
	for _, row := range rows {
		s.publishStatus(row.ID)
	}
}

// onSandboxGone marks sessions whose sandbox was destroyed outside Close.
func (s *Service) onSandboxGone(sandboxID uint) {
	rows := s.SessionsWithResidentStatuses(sandboxID, []sessionstate.Status{sessionstate.Starting, sessionstate.Running})
	for _, r := range rows {
		message := prompts.Text(lang.EN, agentloopmsg.StatusSandboxGone, nil)
		if !s.MarkResidentGone(&r, message) {
			continue
		}
		if c := s.lookup(r.ID); c != nil {
			c.sess.Cancel(true)
		}
		s.clearDeferredQueue(r.ID)
		s.publishStatus(r.ID)
	}
}

// ReconcileSandboxReferences repairs dangling bindings left by older startup
// reconciliation, even when there is no sandbox row left to invoke its hook.
func (s *Service) ReconcileSandboxReferences() {
	rows := s.StartingOrRunningWithResident()
	for _, row := range rows {
		exists, err := s.residentRecords.HasResident(row.SandboxID)
		if err != nil {
			continue
		}
		if !exists {
			s.onSandboxGone(row.SandboxID)
		} else if row.Status == sessionstate.Starting && s.sbx != nil {
			// A crash can also land between committing the resident and
			// notifying its sessions. Re-read the durable result on startup.
			s.syncStartup(&row)
		}
	}
}
