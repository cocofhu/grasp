package services

import (
	"context"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	sandboxrecords "github.com/cocofhu/grasp/internal/sandbox"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
)

// ErrSandboxLimit rejects admission without changing any existing workload.
type ErrSandboxLimit struct{ Max int }

func (e ErrSandboxLimit) Error() string { return e.Text(lang.Default) }

// Text renders the limit in language l.
func (e ErrSandboxLimit) Text(l lang.Tag) string {
	return prompts.Text(l, prompts.ErrorsSandboxLimit, prompts.Args{"Max": e.Max})
}

func (e ErrSandboxLimit) Is(target error) bool { return target == sandboxapi.ErrCapacity }

type SandboxCapacity = sandboxapi.Capacity

func workloadReleasedStatus(status string) bool {
	return status == string(models.SandboxObservationStopped) || status == string(models.SandboxObservationExited) || status == string(models.SandboxObservationNotFound)
}

func (s *SandboxService) Capacity() (SandboxCapacity, error) {
	used, err := sandboxrecords.NewRecords(s.db).Occupied()
	return SandboxCapacity{Used: int(used), Limit: s.MaxSandboxes()}, err
}

type sandboxAdmission interface {
	Create(func(context.Context) error) error
	Reserve(id uint) (func(bool), error)
}

// createSandboxRow reserves capacity before any asynchronous provisioning.
func (s *SandboxService) createSandboxRow(row *sandboxapi.Resident) error {
	return s.admitSandbox(func(ctx context.Context) error {
		return sandboxrecords.NewRecords(s.db).InsertAdmitted(ctx, row)
	})
}

func (s *SandboxService) admitSandbox(insert func(context.Context) error) error {
	s.capacityMu.Lock()
	defer s.capacityMu.Unlock()
	return s.admission.Create(insert)
}

// reserveSandbox includes recovery in the same quota as creation. Its caller
// serializes lifecycle work for this id. release(true) hands the reservation to
// that lifecycle. release(false) rolls back an untouched reservation.
func (s *SandboxService) reserveSandbox(id uint) (func(bool), error) {
	s.capacityMu.Lock()
	defer s.capacityMu.Unlock()
	return s.admission.Reserve(id)
}
