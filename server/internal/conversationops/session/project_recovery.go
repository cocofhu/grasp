package session

import (
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
)

func (s *ConversationService) onSandboxRecovered(sandboxID uint) {
	sb, err := s.sbx.Get(sandboxID)
	if err != nil || (sb.Status != models.SandboxStatusRunning && sb.Status != models.SandboxStatusError) {
		return
	}
	rows := s.SessionsWithResidentStatus(sandboxID, models.ConversationStatusStarting)
	for _, row := range rows {
		if sb.Status == models.SandboxStatusError {
			if s.MarkResidentStartFailed(row.ID, sandboxID, sb.Error) {
				s.publishStatus(row.ID)
			}
			continue
		}
		if s.MarkResidentRecovered(row.ID) {
			s.publishStatus(row.ID)
		}
	}
	if sb.Status != models.SandboxStatusRunning {
		return
	}
	if s.setSandboxPaused(sandboxID, false) {
		s.publishRunningStatus(sandboxID)
	}
	s.retryDeferredRestores(sandboxID)
}

// onSandboxPaused tells open pages once that a running resident was paused by
// the provider; the next recovery clears the mark and publishes again.
func (s *ConversationService) onSandboxPaused(sandboxID uint) {
	if !s.setSandboxPaused(sandboxID, true) {
		return
	}
	rows := s.SessionsWithResidentStatus(sandboxID, models.ConversationStatusRunning)
	for _, row := range rows {
		s.publishStatus(row.ID)
	}
}

// setSandboxPaused records the paused mark and reports whether it changed.
func (s *ConversationService) setSandboxPaused(sandboxID uint, paused bool) bool {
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

func (s *ConversationService) publishRunningStatus(sandboxID uint) {
	rows := s.SessionsWithResidentStatus(sandboxID, models.ConversationStatusRunning)
	for _, row := range rows {
		s.publishStatus(row.ID)
	}
}

// onSandboxGone marks sessions whose sandbox was destroyed outside Close.
func (s *ConversationService) onSandboxGone(sandboxID uint) {
	rows := s.SessionsWithResidentStatuses(sandboxID, []models.ConversationStatus{models.ConversationStatusStarting, models.ConversationStatusRunning})
	for _, r := range rows {
		message := prompts.Text(r.Language(), prompts.StatusSandboxGone, nil)
		if !s.MarkResidentGone(r.ID, sandboxID, message) {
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
func (s *ConversationService) ReconcileSandboxReferences() {
	rows := s.StartingOrRunningWithResident()
	for _, row := range rows {
		exists, err := s.residentRecords.HasResident(row.SandboxID)
		if err != nil {
			continue
		}
		if !exists {
			s.onSandboxGone(row.SandboxID)
		} else if row.Status == models.ConversationStatusStarting && s.sbx != nil {
			// A crash can also land between committing the resident and
			// notifying its sessions. Re-read the durable result on startup.
			s.syncStartup(&row)
		}
	}
}
