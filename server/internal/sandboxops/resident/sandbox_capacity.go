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

// createSandboxRow reserves capacity before any asynchronous provisioning.
func (s *Service) createSandboxRow(row *sandboxrecord.Resident) error {
	return s.admitSandbox(func(ctx context.Context) error {
		return sandboxrecords.NewRecords(s.db).InsertAdmitted(ctx, row)
	})
}

func (s *Service) admitSoloOpening(row *sandboxrecord.Resident, workflow bool) (*sandboxrecord.Resident, error) {
	if !workflow {
		return nil, s.createSandboxRow(row)
	}
	records := sandboxrecords.NewRecords(s.db)
	var prior *sandboxrecord.Resident
	err := s.admitSandbox(func(ctx context.Context) error {
		var err error
		prior, err = records.WorkflowResident(ctx, row.RunID, row.ThreadID)
		if err != nil || prior != nil {
			return err
		}
		return records.InsertAdmitted(ctx, row)
	})
	if err == nil {
		return prior, nil
	}
	var limit sandboxops.ErrSandboxLimit
	if !errors.As(err, &limit) {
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
