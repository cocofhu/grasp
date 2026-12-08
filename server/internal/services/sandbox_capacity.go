package services

import (
	"sync"
	"time"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	sandboxrecords "github.com/cocofhu/grasp/internal/sandbox"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	"github.com/rs/zerolog/log"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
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

// Lock a single database row before counting so two server processes cannot
// both admit against the same free slot. SQLite serializes the write; MySQL
// holds the conflicting row lock until the admission transaction commits.
func lockCapacity(tx *gorm.DB) error {
	return tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "key"}},
		DoUpdates: clause.Assignments(map[string]any{"updated_at": time.Now()}),
	}).Create(&models.Setting{Key: "internal.sandbox_capacity_lock", UpdatedAt: time.Now()}).Error
}

func (s *SandboxService) checkCapacity(tx *gorm.DB) error {
	used, err := sandboxrecords.NewRecords(tx).Occupied()
	if err != nil {
		return err
	}
	if used >= int64(s.MaxSandboxes()) {
		return ErrSandboxLimit{Max: s.MaxSandboxes()}
	}
	return nil
}

// createSandboxRow reserves capacity before any asynchronous provisioning. The
// same transaction handles admission for every purpose, including workflow nodes.
func (s *SandboxService) createSandboxRow(row *models.Sandbox) error {
	s.capacityMu.Lock()
	defer s.capacityMu.Unlock()
	return s.db.Transaction(func(tx *gorm.DB) error {
		if err := lockCapacity(tx); err != nil {
			return err
		}
		if err := s.checkCapacity(tx); err != nil {
			return err
		}
		return sandboxrecords.NewRecords(tx).Insert(row)
	})
}

// reserveSandbox includes recovery in the same quota as creation. Its caller
// serializes lifecycle work for this id. release(true) hands the reservation to
// that lifecycle; it does not publish a ready workload. release(false) rolls
// back only an untouched reservation, before external provisioning has begun.
func (s *SandboxService) reserveSandbox(id uint) (release func(bool), err error) {
	s.capacityMu.Lock()
	defer s.capacityMu.Unlock()
	reserved := false
	err = s.db.Transaction(func(tx *gorm.DB) error {
		if err := lockCapacity(tx); err != nil {
			return err
		}
		records := sandboxrecords.NewRecords(tx)
		row, err := records.Get(id)
		if err != nil {
			return err
		}
		if row.Status != models.SandboxStatusStopped {
			return nil // the existing resource already owns a slot
		}
		if err := s.checkCapacity(tx); err != nil {
			return err
		}
		if err := records.ReserveRecovery(id); err != nil {
			return err
		}
		reserved = true
		return nil
	})
	if err != nil {
		return nil, err
	}
	var once sync.Once
	return func(keepReservation bool) {
		once.Do(func() {
			if !reserved || keepReservation {
				return
			}
			if err := sandboxrecords.NewRecords(s.db).ReleaseRecovery(id); err != nil {
				log.Error().Err(err).Uint("sandbox", id).Msg("persist sandbox capacity reservation result")
			}
		})
	}, nil
}
