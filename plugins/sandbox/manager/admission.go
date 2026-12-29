package sandboxops

import (
	"context"
	"sync"

	"github.com/rs/zerolog/log"
	"gorm.io/gorm"

	installationapi "github.com/cocofhu/grasp/plugins/identity/installation/api"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

// admissionRecords restricts recovery to transactional writes and owner-checked releases.
type admissionRecords interface {
	CountOccupied(context.Context) (int64, error)
	RetainLateStart(ctx context.Context, reservation, name string) (*sandboxrecord.Resident, error)
	ReservationStatus(ctx context.Context, id uint, owner string) (sandboxstate.SandboxStatus, error)
	ReserveRecoveryInTransaction(ctx context.Context, id uint) error
	ReleaseOwnedRecovery(id uint, owner string) error
}

// Admission uses the shared database lock before reserving a slot. The runtime
// caller holds its original process-local capacity lock around each operation.
type Admission struct {
	db         database.Handle
	records    admissionRecords
	lock       installationapi.CapacityPolicy
	maximum    func() int
	limitError func(int) error
}

func NewAdmission(db *gorm.DB, policy installationapi.CapacityPolicy, maximum func() int, limitError func(int) error) *Admission {
	return &Admission{
		db: database.NewHandle(db), records: sandboxrecords.NewRecords(db), lock: policy,
		maximum: maximum, limitError: limitError,
	}
}

func (a *Admission) checkCapacity(ctx context.Context) error {
	limit, err := a.lock.Limit(ctx, a.maximum())
	if err != nil {
		return err
	}
	used, err := a.records.CountOccupied(ctx)
	if err != nil {
		return err
	}
	if used >= int64(limit) {
		return a.limitError(limit)
	}
	return nil
}

func (a *Admission) withLock(ctx context.Context, apply func(context.Context) error) error {
	return a.db.For(ctx).WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		ctx := database.WithTx(tx.Statement.Context, tx)
		if err := a.lock.Acquire(ctx); err != nil {
			return err
		}
		return apply(ctx)
	})
}

// RetainLateStart accounts for an already allocated guest. It must hold a
// slot even when another admission used the last free slot in the meantime.
func (a *Admission) RetainLateStart(ctx context.Context, reservation, name string) (*sandboxrecord.Resident, error) {
	var row *sandboxrecord.Resident
	err := a.withLock(ctx, func(ctx context.Context) error {
		var err error
		row, err = a.records.RetainLateStart(ctx, reservation, name)
		return err
	})
	return row, err
}

func (a *Admission) Create(insert func(context.Context) error) error {
	return a.withLock(context.Background(), func(ctx context.Context) error {
		if err := a.checkCapacity(ctx); err != nil {
			return err
		}
		return insert(ctx)
	})
}

func (a *Admission) Reserve(id uint, owner string) (func(bool), error) {
	reserved := false
	err := a.withLock(context.Background(), func(ctx context.Context) error {
		status, err := a.records.ReservationStatus(ctx, id, owner)
		if err != nil {
			return err
		}
		if status != sandboxstate.SandboxStatusStopped {
			return nil // The existing resource already owns a slot.
		}
		if err := a.checkCapacity(ctx); err != nil {
			return err
		}
		if err := a.records.ReserveRecoveryInTransaction(ctx, id); err != nil {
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
			if err := a.records.ReleaseOwnedRecovery(id, owner); err != nil {
				log.Error().Err(err).Uint("sandbox", id).Msg("persist sandbox capacity reservation result")
			}
		})
	}, nil
}
