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
)

var errLeaseLost = errors.New("sandbox workspace lease expired")

// Lock only for the read/modify/write. No database connection is held over
// Git, a setup command or the archive stream. Lease heartbeats must not
// change UpdatedAt, which also drives allocation recovery.
func (s *Records) editWorkspace(ctx context.Context, id uint, edit func(*sandboxrecord.WorkspaceLeases, time.Time, sandboxstate.SandboxStatus) error) error {
	return s.db.For(ctx).WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var row sandboxschema.Sandbox
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id", "workspace_leases", "status").First(&row, id).Error; err != nil {
			return err
		}
		now := time.Now().UTC()
		leases := &row.WorkspaceLeases
		expired := func(_ string, until time.Time) bool { return !until.After(now) }
		maps.DeleteFunc(leases.Users, expired)
		maps.DeleteFunc(leases.External, expired)
		if !leases.Releasing(now) {
			leases.Writer, leases.Until = "", time.Time{}
		}
		if err := edit(leases, now, row.Status); err != nil {
			return err
		}
		return tx.Model(&row).Select("workspace_leases").UpdateColumns(&row).Error
	})
}

// LockWorkspaceAdmission orders an incoming turn with a remote reclaim.
// The transaction publishes the pending turn before releasing this row lock.
func (s *Records) LockWorkspaceAdmission(ctx context.Context, id uint) error {
	var row sandboxschema.Sandbox
	err := s.db.For(ctx).WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).
		Select("workspace_leases").First(&row, id).Error
	if err == nil && row.WorkspaceLeases.Releasing(time.Now()) {
		return sandboxapi.ErrWorkspaceBusy
	}
	return err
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
		l.External[owner] = now.Add(ttl)
		return nil
	})
}

// CheckWorkspace validates the original holder after any blocking I/O.
// A fresh reader or writer of the same project cannot authorize an old call.
func (s *Records) CheckWorkspace(ctx context.Context, id uint, owner string) error {
	var row sandboxschema.Sandbox
	if err := s.db.For(ctx).WithContext(ctx).Select("workspace_leases", "cleanup_pending", "status").First(&row, id).Error; err != nil {
		return err
	}
	l := row.WorkspaceLeases
	now := time.Now()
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
