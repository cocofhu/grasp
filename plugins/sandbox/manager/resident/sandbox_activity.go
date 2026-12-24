package resident

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	sandboxcodes "github.com/cocofhu/grasp/plugins/sandbox/api/errcodes"
	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
)

// TouchActivity records user access for display. It does not extend the idle
// interval: only model turns do (MarkModelActivity).
func (s *Service) TouchActivity(id uint) {
	if s == nil || id == 0 {
		return
	}
	records := sandboxrecords.NewRecords(s.db)
	if now, err := records.ActivityTime(context.Background()); err == nil {
		_ = records.Touch(id, now)
	}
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
	records := sandboxrecords.NewRecords(s.db)
	now, err := records.ActivityTime(context.Background())
	if err != nil {
		return
	}
	s.mu.Lock()
	if now.After(s.modelActive[id]) {
		s.modelActive[id] = now
	}
	s.mu.Unlock()
	_ = records.MarkModelActivity(id, now)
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
// last model activity and the moment the last IDE disconnected. Manual
// stop compares model activity only, so closing an IDE never fails it.
func (s *Service) reclaimIdleSince(row *sandboxrecord.Resident) time.Time {
	since := s.modelIdleSince(row)
	if t := row.WorkspaceLeases.ExternalEnded; t.After(since) {
		since = t
	}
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
			s.recoveryKinds = map[uint]sandboxstate.SandboxRecoveryKind{}
		}
		s.recoveryKinds[row.ID] = kind
		s.mu.Unlock()
	}
	return kind != sandboxstate.SandboxRecoveryKindSnapshot
}

// RecoveryKindForView describes a resident using saved state or gateway metadata.
// A session without a resident, or a provisioning placeholder, uses the
// creation gateway.
func (s *Service) RecoveryKindForView(row *sandboxrecord.Resident) sandboxstate.SandboxRecoveryKind {
	if row == nil {
		return s.mgr.KnownRecoveryKind("")
	}
	if kind, ok := s.cachedRecoveryKind(row); ok {
		return kind
	}
	if row.Status == sandboxstate.SandboxStatusCreating || row.Status == sandboxstate.SandboxStatusPulling {
		return s.mgr.KnownRecoveryKind("")
	}
	return s.mgr.KnownRecoveryKind(row.Name)
}

func (s *Service) cachedRecoveryKind(row *sandboxrecord.Resident) (sandboxstate.SandboxRecoveryKind, bool) {
	if row.RecoveryKind != sandboxstate.SandboxRecoveryKindUnset {
		return row.RecoveryKind, true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	kind, ok := s.recoveryKinds[row.ID]
	return kind, ok
}

// SetKeepAlive serializes changes with automatic release and restoration.
// It never provisions or wakes a workload.
func (s *Service) SetKeepAlive(ctx context.Context, id uint, on bool) error {
	unlock, err := s.lockSandboxRecovery(ctx, id)
	if err != nil {
		return err
	}
	defer unlock()
	row, err := s.Get(id)
	if err != nil {
		return err
	}
	if !row.HasProject() || row.CleanupPending || row.Status == sandboxstate.SandboxStatusDeleting {
		return apperr.New(http.StatusNotFound, sandboxcodes.SandboxNotFound, "sandbox not found", nil)
	}
	if row.KeepAlive == on {
		return nil
	}
	records := sandboxrecords.NewRecords(s.db)
	now, err := records.ActivityTime(ctx)
	if err != nil {
		return err
	}
	err = records.SetKeepAlive(ctx, id, on, now)
	if errors.Is(err, sandboxapi.ErrWorkspaceBusy) {
		return workspaceWriteConflict()
	}
	return err
}
