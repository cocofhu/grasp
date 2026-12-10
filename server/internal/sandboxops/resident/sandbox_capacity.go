package resident

import (
	"context"

	"github.com/cocofhu/grasp/internal/models"
	sandboxrecords "github.com/cocofhu/grasp/internal/sandbox"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	sandboxrecord "github.com/cocofhu/grasp/internal/sandbox/record"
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
