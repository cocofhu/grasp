package resident

import (
	"context"
	"errors"
	"time"

	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
)

type SandboxCapacity = sandboxapi.Capacity

func workloadReleasedStatus(status string) bool {
	return status == string(sandboxstate.SandboxObservationStopped) || status == string(sandboxstate.SandboxObservationExited) || status == string(sandboxstate.SandboxObservationNotFound)
}

func (s *Service) Capacity() (SandboxCapacity, error) {
	limit, err := s.policy.Limit(context.Background(), s.MaxSandboxes())
	if err != nil {
		return SandboxCapacity{}, err
	}
	used, err := sandboxrecords.NewRecords(s.db).Occupied()
	return SandboxCapacity{Used: int(used), Limit: limit}, err
}

type sandboxAdmission interface {
	Create(func(context.Context) error) error
	RetainLateStart(context.Context, string, string) (*sandboxrecord.Resident, error)
	Reserve(id uint, owner string) (func(bool), error)
}

// createSandboxRow reserves capacity before any asynchronous provisioning.
func (s *Service) createSandboxRow(row *sandboxrecord.Resident) error {
	return s.reserveProjectStart(row, "")
}

// Check the project again inside the capacity transaction. A request can
// wait on a peer or the gateway long after its first project lookup.
func (s *Service) reserveProjectStart(row *sandboxrecord.Resident, previous string) error {
	return s.admitSandbox(func(ctx context.Context) error {
		if !isDoctorProject(row) && s.blockedProject(ctx, row.ProjectOwner, row.ProjectID) {
			return errSandboxNotReady
		}
		records := sandboxrecords.NewRecords(s.db)
		if previous != "" {
			return records.RetryProjectStart(ctx, previous, row)
		}
		return records.InsertAdmitted(ctx, row)
	})
}

func (s *Service) admitSandbox(insert func(context.Context) error) error {
	attempt := func() error {
		s.capacityMu.Lock()
		defer s.capacityMu.Unlock()
		return s.admission.Create(insert)
	}
	err := attempt()
	if !errors.Is(err, sandboxapi.ErrCapacity) {
		return err
	}
	// A gateway outage may have left an uncertain reservation. Recheck
	// outside both the quota lock and the transaction before rejecting.
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if s.startup.RetryStarts(ctx) {
		return attempt()
	}
	return err
}

// reserveSandbox includes recovery in the same quota as creation. Its caller
// serializes lifecycle work for this id. release(true) hands the reservation to
// that lifecycle. release(false) rolls back an untouched reservation.
func (s *Service) reserveSandbox(id uint, owner string) (func(bool), error) {
	s.capacityMu.Lock()
	defer s.capacityMu.Unlock()
	return s.admission.Reserve(id, owner)
}
