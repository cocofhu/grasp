package resident

import (
	"context"
	"errors"

	"github.com/cocofhu/grasp/internal/models"
	sandboxrecords "github.com/cocofhu/grasp/internal/sandbox"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	sandboxrecord "github.com/cocofhu/grasp/internal/sandbox/record"
	"github.com/cocofhu/grasp/internal/sandboxops"
)

type SandboxCapacity = sandboxapi.Capacity

func workloadReleasedStatus(status string) bool {
	return status == string(models.SandboxObservationStopped) || status == string(models.SandboxObservationExited) || status == string(models.SandboxObservationNotFound)
}

func (s *Service) Capacity() (SandboxCapacity, error) {
	used, err := sandboxrecords.NewRecords(s.db).Occupied()
	return SandboxCapacity{Used: int(used), Limit: s.MaxSandboxes()}, err
}

type sandboxAdmission interface {
	Create(func(context.Context) error) error
	Reserve(id uint) (func(bool), error)
}

// admitSoloOpening reserves capacity and binds a new sandbox in one transaction.
func (s *Service) admitSoloOpening(row *sandboxrecord.Resident, workflow bool, bind func(context.Context, uint) error) (*sandboxrecord.Resident, error) {
	records := sandboxrecords.NewRecords(s.db)
	var prior *sandboxrecord.Resident
	err := s.admitSandbox(func(ctx context.Context) error {
		if workflow {
			var err error
			prior, err = records.WorkflowResident(ctx, row.RunID, row.ThreadID)
			if err != nil || prior != nil {
				return err
			}
		}
		// Roll back the reservation if the session changed or the binding
		// write failed. The gateway only sees committed reservations.
		if err := records.InsertAdmitted(ctx, row); err != nil || bind == nil {
			return err
		}
		return bind(ctx, row.ID)
	})
	if err == nil {
		return prior, nil
	}
	var limit sandboxops.ErrSandboxLimit
	if !workflow || !errors.As(err, &limit) {
		return nil, err
	}
	// A simultaneous opener can claim the last available slot. The
	// reservation still belongs to this session and can be adopted.
	if existing, lookupErr := records.WorkflowResident(context.Background(), row.RunID, row.ThreadID); lookupErr == nil && existing != nil {
		return existing, nil
	}
	return nil, err
}

func (s *Service) admitSandbox(insert func(context.Context) error) error {
	s.capacityMu.Lock()
	defer s.capacityMu.Unlock()
	return s.admission.Create(insert)
}

// reserveSandbox includes recovery in the same quota as creation. Its caller
// serializes lifecycle work for this id. release(true) hands the reservation to
// that lifecycle. release(false) rolls back an untouched reservation.
func (s *Service) reserveSandbox(id uint) (func(bool), error) {
	s.capacityMu.Lock()
	defer s.capacityMu.Unlock()
	return s.admission.Reserve(id)
}
