package sandboxops

import (
	"context"
	"sync"

	"github.com/rs/zerolog/log"
	"gorm.io/gorm"

	installationapi "github.com/cocofhu/grasp/plugins/identity/installation/api"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

// Admission uses the shared database lock before reserving a slot. The runtime
// caller holds its original process-local capacity lock around each operation.
type Admission struct {
	db         database.Handle
	records    sandboxrecords.Records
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

func (a *Admission) Create(insert func(context.Context) error) error {
	return a.db.For(context.Background()).Transaction(func(tx *gorm.DB) error {
		ctx := database.WithTx(tx.Statement.Context, tx)
		if err := a.lock.Acquire(ctx); err != nil {
			return err
		}
		if err := a.checkCapacity(ctx); err != nil {
			return err
		}
		return insert(ctx)
	})
}

func (a *Admission) Reserve(id uint, owner string) (func(bool), error) {
	reserved := false
	err := a.db.For(context.Background()).Transaction(func(tx *gorm.DB) error {
		ctx := database.WithTx(tx.Statement.Context, tx)
		if err := a.lock.Acquire(ctx); err != nil {
			return err
		}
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
