package sandboxops

import (
	"context"
	"time"

	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	sandboxrecord "github.com/cocofhu/grasp/internal/sandbox/api/record"
	sandboxrecords "github.com/cocofhu/grasp/internal/sandbox/api/storage"

	"github.com/rs/zerolog/log"
)

// IdleSweeper applies the idle policy to the owner's persisted residents.
type IdleSweeper struct {
	Records sandboxrecords.Records

	Retry          func(context.Context)
	Exempt         func(context.Context, *sandboxrecord.Resident) bool
	ModelBusy      func(*sandboxrecord.Resident) bool
	ModelIdleSince func(*sandboxrecord.Resident) time.Time
	MarkActivity   func(uint)
	ExternalBusy   func(uint) bool
	Due            func(*sandboxrecord.Resident, time.Time) bool
	KeepAlive      func(*sandboxrecord.Resident) bool
	Trim           func(context.Context, sandboxrecord.Resident, time.Time)
	LockResident   func(context.Context, uint) (func(), error)
	Reclaim        func(context.Context, uint) error
	ReclaimLocked  func(context.Context, uint, bool) error
}

// CleanupIdle saves and releases all currently idle environments.
func (s IdleSweeper) CleanupIdle(ctx context.Context, owner string) (sandboxapi.CleanupResult, error) {
	var result sandboxapi.CleanupResult
	rows, err := s.Records.RunningResidents()
	if err != nil {
		return result, err
	}
	for _, row := range rows {
		if owner == "" || row.ProjectOwner != owner {
			continue
		}
		if s.ModelBusy(&row) || s.ExternalBusy(row.ID) || s.KeepAlive(&row) {
			result.Skipped++
			continue
		}
		if err := s.Reclaim(ctx, row.ID); err != nil {
			result.Failed++
		} else {
			result.Stopped++
		}
	}
	return result, nil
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
	for _, row := range rows {
		if ctx.Err() != nil {
			return
		}
		now := time.Now()
		exempt := s.Exempt(ctx, &row)
		if s.ModelBusy(&row) {
			// Long turns keep the persisted interval fresh across restarts.
			if now.Sub(s.ModelIdleSince(&row)) >= time.Minute {
				s.MarkActivity(row.ID)
			}
			continue
		}
		if s.ExternalBusy(row.ID) {
			continue
		}
		if exempt || !s.Due(&row, now) || s.KeepAlive(&row) {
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
