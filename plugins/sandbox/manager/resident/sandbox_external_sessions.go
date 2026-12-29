package resident

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/cocofhu/grasp/plugins/sandbox/api/sshaccess"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
)

// AuthorizeSSH does not reveal whether another user's project exists.
func (s *Service) AuthorizeSSH(username string, id uint) error {
	_, err := s.sshTarget(context.Background(), username, id)
	return err
}

func (s *Service) sshTarget(ctx context.Context, username string, id uint) (*sandboxrecord.Resident, error) {
	row, err := sandboxrecords.NewRecords(s.db).GetOwned(ctx, id, username)
	if err != nil || row.CleanupPending || s.blockedProject(ctx, username, row.ProjectID) {
		return nil, errSSHNoAccess(id)
	}
	return row, nil
}

// AcquireSSH keeps wake, dial and lease acquisition under the recovery lock.
// An idle save either finishes before the wake or sees the external session.
func (s *Service) AcquireSSH(ctx context.Context, username string, id uint) (sshaccess.Lease, error) {
	return s.acquireSSH(ctx, username, id, workspaceLease)
}

func (s *Service) acquireSSH(ctx context.Context, username string, id uint, ttl time.Duration) (sshaccess.Lease, error) {
	row, err := s.sshTarget(ctx, username, id)
	if err != nil {
		return sshaccess.Lease{}, err
	}
	if s.mgr == nil || row.Name == "" {
		return sshaccess.Lease{}, errSandboxNotReady
	}
	unlock, err := s.lockSandboxRecovery(ctx, row.ID)
	if err != nil {
		return sshaccess.Lease{}, err
	}
	defer unlock()
	sb, _, err := s.ensureRunningLocked(ctx, row)
	if err != nil {
		return sshaccess.Lease{}, err
	}
	cli, err := sb.DialSSH(ctx)
	if err != nil {
		return sshaccess.Lease{}, err
	}
	release, err := s.holdExternalSession(ctx, row.ID, sandboxrecords.NewRecords(s.db), cli, ttl)
	if err != nil {
		_ = cli.Close()
		return sshaccess.Lease{}, err
	}
	return sshaccess.Lease{Forward: cli, Release: release}, nil
}

type externalLeases interface {
	leaseHeartbeat
	AcquireExternal(ctx context.Context, id uint, owner string, ttl time.Duration) error
}

type leasedForward interface {
	Limit(time.Time) error
	Close() error
}

func (s *Service) holdExternalSession(ctx context.Context, id uint, records externalLeases, forward leasedForward, ttl time.Duration) (func(), error) {
	if s == nil || id == 0 {
		return func() {}, nil
	}
	var unpin func()
	var closeForward context.CancelFunc
	if records != nil {
		owner := uuid.NewString()
		started := time.Now()
		if err := records.AcquireExternal(ctx, id, owner, ttl); err != nil {
			return nil, err
		}
		var renewed func(time.Time) error
		if forward != nil {
			// Measure from before each round trip. A delayed database reply
			// cannot buy the gateway additional time to write.
			closeForward = sync.OnceFunc(func() { _ = forward.Close() })
			renewed = func(start time.Time) error { return forward.Limit(start.Add(ttl * 3 / 4)) }
			if err := renewed(started); err != nil {
				cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
				defer cancel()
				return nil, errors.Join(err, records.ReleaseWorkspace(cleanup, id, owner))
			}
		}
		unpin = keepLease(ctx, records, id, owner, closeForward, renewed, ttl)
	}
	s.mu.Lock()
	if s.externalSessions == nil {
		s.externalSessions = map[uint]int{}
	}
	s.externalSessions[id]++
	s.mu.Unlock()
	return sync.OnceFunc(func() {
		if closeForward != nil {
			closeForward()
		}
		if unpin != nil {
			unpin()
		}
		s.releaseExternalSession(id)
	}), nil
}

func (s *Service) releaseExternalSession(id uint) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.externalSessions[id] <= 1 {
		delete(s.externalSessions, id)
		// The shared lease records the last disconnect or expiry before this
		// callback. A late local cleanup must not restart that interval.
		if s.db != nil {
			return
		}
		if s.externalEnded == nil {
			s.externalEnded = map[uint]time.Time{}
		}
		s.externalEnded[id] = time.Now()
		return
	}
	s.externalSessions[id]--
}

// ExternalSessions reports how many connections this controller holds.
func (s *Service) ExternalSessions(id uint) int {
	if s == nil {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.externalSessions[id]
}

func (s *Service) externalBusy(id uint) bool {
	return s.ExternalSessions(id) > 0
}

func (s *Service) externalInUse(row *sandboxrecord.Resident) bool {
	return s.externalBusy(row.ID) || len(row.WorkspaceLeases.External) > 0
}
