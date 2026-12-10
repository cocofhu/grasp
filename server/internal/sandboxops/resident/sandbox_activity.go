package resident

import (
	"context"
	"strings"
	"time"

	"github.com/cocofhu/grasp/internal/models"
	sandboxrecords "github.com/cocofhu/grasp/internal/sandbox"
	sandboxrecord "github.com/cocofhu/grasp/internal/sandbox/record"
)

// TouchActivity records user access for display. It does not extend the idle
// interval: only model turns do (MarkModelActivity).
func (s *Service) TouchActivity(id uint) {
	if s == nil || id == 0 {
		return
	}
	_ = sandboxrecords.NewRecords(s.db).Touch(id, time.Now())
}

func (s *Service) TouchActivityByName(name string) {
	if id := s.sandboxIDByName(name); id != 0 {
		s.TouchActivity(id)
	}
}

// MarkModelActivity restarts the idle interval: a model turn is running, has
// just ended, or the environment just became ready.
func (s *Service) MarkModelActivity(id uint) {
	if s == nil || id == 0 {
		return
	}
	now := time.Now()
	s.mu.Lock()
	s.modelActive[id] = now
	s.mu.Unlock()
	_ = sandboxrecords.NewRecords(s.db).MarkModelActivity(id, now)
}

func (s *Service) MarkModelActivityByName(name string) {
	if id := s.sandboxIDByName(name); id != 0 {
		s.MarkModelActivity(id)
	}
}

func (s *Service) sandboxIDByName(name string) uint {
	if s == nil || strings.TrimSpace(name) == "" {
		return 0
	}
	return sandboxrecords.NewRecords(s.db).IDByName(name)
}

// modelIdleSince is when the current idle interval began. Rows written before
// ModelActiveAt existed fall back to their last access.
func (s *Service) modelIdleSince(row *sandboxrecord.Resident) time.Time {
	since := row.CreatedAt
	switch {
	case row.ModelActiveAt != nil:
		since = *row.ModelActiveAt
	case row.LastActiveAt != nil:
		since = *row.LastActiveAt
	}
	s.mu.Lock()
	if t := s.modelActive[row.ID]; t.After(since) {
		since = t
	}
	s.mu.Unlock()
	return since
}

// reclaimIdleSince starts the automatic reclaim countdown: the later of the
// last model activity and the moment the last local IDE disconnected. Manual
// stop compares model activity only, so closing an IDE never fails it.
func (s *Service) reclaimIdleSince(row *sandboxrecord.Resident) time.Time {
	since := s.modelIdleSince(row)
	s.mu.Lock()
	if t := s.externalEnded[row.ID]; t.After(since) {
		since = t
	}
	s.mu.Unlock()
	return since
}

func (s *Service) forgetModelActivity(id uint) {
	s.mu.Lock()
	delete(s.modelActive, id)
	delete(s.externalEnded, id)
	delete(s.memoryTrims, id)
	delete(s.recoveryKinds, id)
	s.mu.Unlock()
}

// idleReclaimExempt reports Docker/Kubernetes environments. Releasing them
// removes the container and stops every process, so idle time never does;
// only manual Stop, Cancel or Close release them. An unresolved kind keeps
// the environment until the gateway answers.
func (s *Service) idleReclaimExempt(ctx context.Context, row *sandboxrecord.Resident) bool {
	kind, ok := s.cachedRecoveryKind(row)
	if !ok {
		k, err := s.mgr.RecoveryKind(ctx, row.Name)
		if err != nil {
			return true
		}
		kind = k
		s.mu.Lock()
		if s.recoveryKinds == nil {
			s.recoveryKinds = map[uint]models.SandboxRecoveryKind{}
		}
		s.recoveryKinds[row.ID] = kind
		s.mu.Unlock()
	}
	return kind != models.SandboxRecoveryKindSnapshot
}

// RecoveryKindForView describes a resident using saved state or gateway metadata.
// A session without a resident, or a provisioning placeholder, uses the
// creation gateway.
func (s *Service) RecoveryKindForView(row *sandboxrecord.Resident) models.SandboxRecoveryKind {
	if row == nil {
		return s.mgr.KnownRecoveryKind("")
	}
	if kind, ok := s.cachedRecoveryKind(row); ok {
		return kind
	}
	if row.Status == models.SandboxStatusCreating || row.Status == models.SandboxStatusPulling {
		return s.mgr.KnownRecoveryKind("")
	}
	return s.mgr.KnownRecoveryKind(row.Name)
}

// RunsIdleReclaimExempt reports true for known file-based sandboxes and false
// when at least one sandbox supports reclaim. Unresolved runs are omitted.
func (s *Service) RunsIdleReclaimExempt(runIDs []string) map[string]bool {
	out := map[string]bool{}
	if s == nil || len(runIDs) == 0 {
		return out
	}
	rows, err := sandboxrecords.NewRecords(s.db).ForRuns(runIDs)
	if err != nil {
		return out
	}
	kinds := make(map[string]models.SandboxRecoveryKind, len(runIDs))
	for i := range rows {
		row := &rows[i]
		kind := s.RecoveryKindForView(row)
		previous, seen := kinds[row.RunID]
		// A snapshot establishes support. Unknown residents leave exemption
		// unresolved unless another resident already established support.
		if !seen || previous == models.SandboxRecoveryKindFiles || kind == models.SandboxRecoveryKindSnapshot {
			kinds[row.RunID] = kind
		}
	}
	defaultKind := s.RecoveryKindForView(nil)
	for _, id := range runIDs {
		kind, seen := kinds[id]
		if !seen {
			kind = defaultKind
		}
		if kind != models.SandboxRecoveryKindUnset {
			out[id] = kind == models.SandboxRecoveryKindFiles
		}
	}
	return out
}

func (s *Service) cachedRecoveryKind(row *sandboxrecord.Resident) (models.SandboxRecoveryKind, bool) {
	if row.RecoveryKind != models.SandboxRecoveryKindUnset {
		return row.RecoveryKind, true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	kind, ok := s.recoveryKinds[row.ID]
	return kind, ok
}

// keepAlive reports whether the owning Solo session or run disabled automatic
// idle reclaim. Lookup failures keep the environment.
func (s *Service) keepAlive(row *sandboxrecord.Resident) bool {
	return s.runResidents.KeepAlive(row.Purpose, row.ID, row.RunID)
}
