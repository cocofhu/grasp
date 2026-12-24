package sandboxops

import (
	"context"
	"errors"
	"time"

	"github.com/rs/zerolog/log"

	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
)

// IdleSweeper applies the idle policy to the owner's persisted residents.
type IdleSweeper struct {
	Records sandboxrecords.Records

	Retry          func(context.Context)
	Exempt         func(context.Context, *sandboxrecord.Resident) bool
	ModelBusy      func(*sandboxrecord.Resident) bool
	ModelIdleSince func(*sandboxrecord.Resident) time.Time
	MarkActivity   func(uint)
	ExternalBusy   func(*sandboxrecord.Resident) bool
	Due            func(*sandboxrecord.Resident, time.Time) bool
	Trim           func(context.Context, sandboxrecord.Resident, time.Time)
	LockResident   func(context.Context, uint) (func(), error)
	ReclaimLocked  func(context.Context, uint, bool) error
}

// CleanupIdle saves and releases the active owner's idle environments.
func (s IdleSweeper) CleanupIdle(ctx context.Context, owner string) (sandboxapi.CleanupResult, error) {
	var result sandboxapi.CleanupResult
	ids, err := s.Records.RunningOwnedIDs(ctx, owner)
	if err != nil {
		return result, err
	}
	for _, id := range ids {
		if err := s.cleanupOne(ctx, id, owner, &result); err != nil {
			result.Failed++
		}
	}
	return result, nil
}

// A project can change its idle policy after the inventory read. Recheck
// under the same lock used for recovery and per-project configuration.
func (s IdleSweeper) cleanupOne(ctx context.Context, id uint, owner string, result *sandboxapi.CleanupResult) error {
	unlock, err := s.LockResident(ctx, id)
	if err != nil {
		return err
	}
	defer unlock()
	row, err := s.Records.Get(id)
	if err != nil {
		return err
	}
	if !row.OwnedBy(owner) || row.KeepAlive || s.ModelBusy(row) || s.ExternalBusy(row) {
		result.Skipped++
		return nil
	}
	if err := s.ReclaimLocked(ctx, id, false); err != nil {
		if errors.Is(err, sandboxapi.ErrWorkspaceBusy) {
			result.Skipped++
			return nil
		}
		return err
	}
	result.Stopped++
	return nil
}

// RunSweeper saves idle environments and retries authorized cleanup.
func (s IdleSweeper) Run(ctx context.Context) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.Sweep(ctx)
		}
	}
}

// Sweep retries pending recovery and evaluates each running resident.
func (s IdleSweeper) Sweep(ctx context.Context) {
	s.Retry(ctx)
	if rows, err := s.Records.IdleSweepResidents(); err == nil {
		s.SweepRows(ctx, rows)
	}
}

func (s IdleSweeper) SweepRows(ctx context.Context, rows []sandboxrecord.Resident) {
	if len(rows) == 0 || ctx.Err() != nil {
		return
	}
	now, err := s.Records.ActivityTime(ctx)
	if err != nil {
		return
	}
	for _, row := range rows {
		if ctx.Err() != nil {
			return
		}
		exempt := s.Exempt(ctx, &row)
		if s.ModelBusy(&row) {
			// Long turns keep the persisted interval fresh across restarts.
			if now.Sub(s.ModelIdleSince(&row)) >= time.Minute {
				s.MarkActivity(row.ID)
			}
			continue
		}
		if s.ExternalBusy(&row) {
			continue
		}
		if exempt || !s.Due(&row, now) || row.KeepAlive {
			s.Trim(ctx, row, now)
			continue
		}
		unlock, err := s.LockResident(ctx, row.ID)
		if err != nil {
			return
		}
		err = s.ReclaimLocked(ctx, row.ID, true)
		unlock()
		if err != nil {
			log.Debug().Err(err).Str("name", row.Name).Msg("idle save deferred")
		}
	}
}
