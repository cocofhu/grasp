package store

import (
	"context"
	"errors"
	"maps"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
	"github.com/cocofhu/grasp/plugins/storage/sqlutil"
)

var errLeaseLost = errors.New("sandbox workspace lease expired")

// leaseTime reads the primary's current time. Call it after acquiring the row
// lock so waiting for a lease cannot extend the previous owner's deadline.
func leaseTime(db *gorm.DB) (time.Time, error) {
	var millis int64
	if err := db.Session(&gorm.Session{NewDB: true}).Raw("SELECT " + sqlutil.ClockMillis(db)).Scan(&millis).Error; err != nil {
		return time.Time{}, err
	}
	return time.UnixMilli(millis).UTC(), nil
}

func expireWorkspaceLeases(leases *sandboxrecord.WorkspaceLeases, now time.Time) {
	expired := func(_ string, until time.Time) bool { return !until.After(now) }
	maps.DeleteFunc(leases.Bundles, func(_ string, grant sandboxrecord.BundleGrant) bool {
		return !grant.Until.After(now)
	})
	maps.DeleteFunc(leases.Users, expired)
	// A crashed IDE gateway cannot report the last disconnect. Use the
	// last lease deadline so repeated reads never extend the idle interval.
	last := leases.ExternalEnded
	for owner, until := range leases.External {
		if !until.After(now) {
			delete(leases.External, owner)
			if until.After(last) {
				last = until
			}
		}
	}
	if len(leases.External) == 0 {
		leases.ExternalEnded = last
	}
	if !leases.Releasing(now) {
		leases.Writer, leases.Until = "", time.Time{}
	}
}

// A snapshot of many residents needs at most one database time query.
// A single resident with no active leases needs none.
type leaseSnapshot struct{ now time.Time }

func (snapshot *leaseSnapshot) filter(db *gorm.DB, row *sandboxschema.Sandbox) error {
	leases := &row.WorkspaceLeases
	if len(leases.Bundles) == 0 && leases.Writer == "" && len(leases.Users) == 0 && len(leases.External) == 0 {
		return nil
	}
	if snapshot.now.IsZero() {
		now, err := leaseTime(db)
		if err != nil {
			return err
		}
		snapshot.now = now
	}
	expireWorkspaceLeases(leases, snapshot.now)
	return nil
}

func liveWorkspace(db *gorm.DB, row *sandboxschema.Sandbox) error {
	var snapshot leaseSnapshot
	return snapshot.filter(db, row)
}

// Lock only for the read/modify/write. No database connection is held over
// Git, a setup command or the archive stream. Lease heartbeats must not
// change UpdatedAt, which also drives allocation recovery.
func (s *Records) editWorkspace(ctx context.Context, id uint, edit func(*sandboxrecord.WorkspaceLeases, time.Time, sandboxstate.SandboxStatus) error) error {
	return s.db.For(ctx).WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var row sandboxschema.Sandbox
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id", "workspace_leases", "status").First(&row, id).Error; err != nil {
			return err
		}
		now, err := leaseTime(tx)
		if err != nil {
			return err
		}
		leases := &row.WorkspaceLeases
		expireWorkspaceLeases(leases, now)
		// A cleanup pass only needs to persist the expired lease removals.
		if edit != nil {
			if err := edit(leases, now, row.Status); err != nil {
				return err
			}
		}
		return tx.Model(&row).Select("workspace_leases").UpdateColumns(&row).Error
	})
}

// LockWorkspaceAdmission orders an incoming turn with a remote reclaim.
// The transaction publishes the pending turn before releasing this row lock.
func (s *Records) LockWorkspaceAdmission(ctx context.Context, id uint) error {
	var row sandboxschema.Sandbox
	db := s.db.For(ctx).WithContext(ctx)
	err := db.Clauses(clause.Locking{Strength: "UPDATE"}).
		Select("workspace_leases").First(&row, id).Error
	if err != nil || row.WorkspaceLeases.Writer == "" {
		return err
	}
	now, err := leaseTime(db)
	if err != nil {
		return err
	}
	if row.WorkspaceLeases.Releasing(now) {
		return sandboxapi.ErrWorkspaceBusy
	}
	return nil
}

func (s *Records) AcquireWorkspace(ctx context.Context, id uint, owner string, exclusive bool, ttl time.Duration) error {
	return s.editWorkspace(ctx, id, func(l *sandboxrecord.WorkspaceLeases, now time.Time, _ sandboxstate.SandboxStatus) error {
		if l.Writer != "" || exclusive && len(l.Users) > 0 {
			return sandboxapi.ErrWorkspaceBusy
		}
		if exclusive {
			l.Writer, l.Until = owner, now.Add(ttl)
			return nil
		}
		if l.Users == nil {
			l.Users = make(map[string]time.Time)
		}
		l.Users[owner] = now.Add(ttl)
		return nil
	})
}

// AcquireProjectRemoval revokes readers and connections after project
// admission is fenced. Never steal a writer performing a provider transition.
func (s *Records) AcquireProjectRemoval(ctx context.Context, target *sandboxrecord.Resident, owner string, ttl time.Duration) error {
	if !target.HasProject() || target.ID == 0 || target.Name == "" || owner == "" {
		return errLeaseLost
	}
	return s.db.For(ctx).WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var row sandboxschema.Sandbox
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&row, target.ID).Error; err != nil {
			return err
		}
		if row.Name != target.Name || row.ProjectID != target.ProjectID || row.ProjectOwner != target.ProjectOwner {
			return errLeaseLost
		}
		now, err := leaseTime(tx)
		if err != nil {
			return err
		}
		leases := &row.WorkspaceLeases
		expireWorkspaceLeases(leases, now)
		if leases.Writer != "" {
			return sandboxapi.ErrWorkspaceBusy
		}
		leases.Users, leases.External = nil, nil
		leases.Writer, leases.Until = owner, now.Add(ttl)
		return tx.Model(&row).Select("workspace_leases").UpdateColumns(&row).Error
	})
}

// AcquireExternal serializes registration with the idle writer's final
// check. A connection cannot attach to a guest already being released.
func (s *Records) AcquireExternal(ctx context.Context, id uint, owner string, ttl time.Duration) error {
	return s.editWorkspace(ctx, id, func(l *sandboxrecord.WorkspaceLeases, now time.Time, status sandboxstate.SandboxStatus) error {
		if l.Writer != "" || status != sandboxstate.SandboxStatusRunning {
			return sandboxapi.ErrWorkspaceBusy
		}
		if l.External == nil {
			l.External = make(map[string]time.Time)
		}
		l.ExternalEnded = time.Time{}
		l.External[owner] = now.Add(ttl)
		return nil
	})
}

// CheckWorkspace validates the original holder after any blocking I/O.
// A fresh reader or writer of the same project cannot authorize an old call.
func (s *Records) CheckWorkspace(ctx context.Context, id uint, owner string) error {
	var row sandboxschema.Sandbox
	db := s.db.For(ctx).WithContext(ctx)
	if err := db.Select("workspace_leases", "cleanup_pending", "status").First(&row, id).Error; err != nil {
		return err
	}
	l := row.WorkspaceLeases
	now, err := leaseTime(db)
	if err != nil {
		return err
	}
	if !row.CleanupPending && owner != "" {
		if l.Writer == owner && l.Releasing(now) {
			return nil
		}
		if row.Status == sandboxstate.SandboxStatusRunning && l.Users[owner].After(now) {
			return nil
		}
	}
	return errLeaseLost
}

func (s *Records) RenewWorkspace(ctx context.Context, id uint, owner string, ttl time.Duration) error {
	return s.editWorkspace(ctx, id, func(l *sandboxrecord.WorkspaceLeases, now time.Time, _ sandboxstate.SandboxStatus) error {
		if l.Writer == owner {
			l.Until = now.Add(ttl)
		} else if _, ok := l.External[owner]; ok {
			l.External[owner] = now.Add(ttl)
		} else if _, ok := l.Users[owner]; ok {
			l.Users[owner] = now.Add(ttl)
		} else {
			return errLeaseLost
		}
		return nil
	})
}

func (s *Records) ReleaseWorkspace(ctx context.Context, id uint, owner string) error {
	return s.editWorkspace(ctx, id, func(l *sandboxrecord.WorkspaceLeases, now time.Time, _ sandboxstate.SandboxStatus) error {
		if _, ok := l.External[owner]; ok {
			delete(l.External, owner)
			if len(l.External) == 0 {
				l.ExternalEnded = now
			}
		}
		if l.Writer == owner {
			l.Writer, l.Until = "", time.Time{}
		}
		delete(l.Users, owner)
		return nil
	})
}
