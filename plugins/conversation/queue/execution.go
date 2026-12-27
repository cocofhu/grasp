package turnqueue

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	turnqueueschema "github.com/cocofhu/grasp/plugins/conversation/queue/schema"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/storage/database"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
	"github.com/cocofhu/grasp/plugins/storage/sqlutil"
)

type executionToken struct {
	key, claim string
	epoch      int64
}

func (p *PendingStore) currentEpoch(key, claim string) int64 {
	held := p.owner.Load()
	if held == nil || held.key != key || held.claim != claim {
		return 0
	}
	return held.epoch
}

const leaseDuration = 15 * time.Second
const heartbeatInterval = leaseDuration / 3

// ObservationWindow bounds repeated inconclusive reconnects by one lease.
// A detached owner leaves the durable operation for the next claimant.
const ObservationWindow = leaseDuration

func clockMillis(tx *gorm.DB) string { return sqlutil.ClockMillis(tx) }

func databaseMillis(tx *gorm.DB) (int64, error) {
	var now int64
	err := tx.Raw("SELECT " + clockMillis(tx)).Scan(&now).Error
	return now, err
}

func claimOf(payload []byte) string {
	var head struct{ Claim string }
	if json.Unmarshal(payload, &head) != nil {
		return ""
	}
	return head.Claim
}

func execution(tx *gorm.DB, key string) *gorm.DB {
	return tx.Model(&turnqueueschema.ChatExecution{}).Where("session_id = ?", key)
}

// ActiveEpoch obtains a fence only for a live activation of this exact
// operation. The database clock is authoritative even after a local pause.
func (p *PendingStore) ActiveEpoch(ctx context.Context, key, turn, claim string) (int64, error) {
	var row turnqueueschema.ChatExecution
	db := database.NewHandle(p.db).For(ctx).WithContext(ctx)
	err := execution(db, key).Select("epoch").Where("turn_id = ? AND claim = ? AND expires_at > "+clockMillis(db), turn, claim).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return 0, ErrQueueReplaced
	}
	return row.Epoch, err
}

func transitionClaims(before []turnqueueschema.ChatPendingTurn, after []PendingTurn) (prev, next, turn string) {
	if len(before) > 0 && before[0].Started {
		prev = claimOf(before[0].Payload)
	}
	if len(after) > 0 && after[0].Started {
		next = claimOf(after[0].Payload)
		turn = after[0].ID
	}
	return prev, next, turn
}

// Even an edit with no active head must respect the waiters held for review.
func guardWaitingEdit(tx *gorm.DB, key string) error {
	var held int64
	if err := execution(tx, key).Where("review_id <> ?", "").Count(&held).Error; err != nil {
		return err
	}
	if held != 0 {
		return ErrQueueReplaced
	}
	return nil
}

// transitionExecution is called after locking the FIFO, even for checkpoints
// that leave the payload unchanged. Nobody can reanimate an expired lease.
// Owners close a live epoch. Recovery may only replace a dead one.
func (p *PendingStore) transitionExecution(tx *gorm.DB, key string, before []turnqueueschema.ChatPendingTurn, after []PendingTurn, revoke bool) (int64, error) {
	prev, next, turn := transitionClaims(before, after)
	if prev == "" && next == "" {
		return 0, guardWaitingEdit(tx, key)
	}
	var row turnqueueschema.ChatExecution
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("session_id = ?", key).Take(&row).Error
	missing := errors.Is(err, gorm.ErrRecordNotFound)
	if missing {
		if prev != "" {
			return 0, ErrQueueReplaced
		}
		row.SessionID = key
	} else if err != nil {
		return 0, err
	}
	if row.ReviewID != "" || (next != "" && row.ActionState != "" && row.TurnID != turn) {
		return 0, ErrQueueReplaced
	}
	if next != "" && next != prev {
		if err := p.reserveExecution(tx, key); err != nil {
			return 0, err
		}
	}
	now, err := databaseMillis(tx)
	if err != nil {
		return 0, err
	}
	if err := p.checkTransition(row, prev, next, now, revoke); err != nil {
		return 0, err
	}
	if row.PlatformBinding != nil && next != "" && row.TurnID == turn && !platformCheckpoint(after[0].Payload, row.PlatformBinding.Target.WorkerGeneration) {
		if err := revokePlatform(tx, key, turn); err != nil {
			return 0, err
		}
		row.PlatformDigest = nil
		row.PlatformExpiresAt = 0
	}
	if prev == next {
		if row.TurnID != turn {
			return 0, ErrQueueReplaced
		}
		return row.Epoch, nil
	}
	if row.TurnID != turn && row.PlatformBinding != nil {
		if err := execution(tx, key).Updates(map[string]any{"platform_digest": nil, "platform_expires_at": 0, "platform_binding": nil}).Error; err != nil {
			return 0, err
		}
		row.PlatformGrant = turnqueueschema.PlatformGrant{}
	}
	if next == "" {
		return 0, retireExecution(tx, row, after)
	}
	row.Epoch++
	row.TurnID, row.Claim, row.ExpiresAt = turn, &next, now+leaseDuration.Milliseconds()
	if missing {
		return row.Epoch, tx.Create(&row).Error
	}
	return row.Epoch, execution(tx, key).Updates(&row).Error
}

func (p *PendingStore) checkTransition(row turnqueueschema.ChatExecution, prev, next string, now int64, revoke bool) error {
	if row.Claim == nil {
		if prev != "" {
			return ErrQueueReplaced
		}
		return nil
	}
	if *row.Claim != prev {
		return ErrQueueReplaced
	}
	epoch := p.currentEpoch(row.SessionID, prev)
	if row.ExpiresAt <= now {
		if epoch != 0 || prev == next {
			return ErrQueueReplaced
		}
	} else if epoch != row.Epoch && !revoke {
		// Only an explicit cancellation of this exact snapshot may revoke
		// a live lease. The clear policy still has to approve every row
		// before commit, including the dispatch checkpoint.
		return ErrQueueReplaced
	}
	return nil
}

// Both PostgreSQL and MySQL can evaluate the expiry predicate before
// waiting for a row lock. Always read the clock in a subsequent statement.
func (p *PendingStore) renew(ctx context.Context, key, claim string, epoch int64) error {
	db := p.db.WithContext(ctx)
	if db.Name() == sqlutil.SQLiteDialect {
		return renewLease(db, key, claim, epoch)
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var row turnqueueschema.ChatExecution
		err := execution(tx, key).Where("claim = ? AND epoch = ?", claim, epoch).Clauses(clause.Locking{Strength: "UPDATE"}).Select("epoch").Take(&row).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrQueueReplaced
		}
		if err != nil {
			return err
		}
		if _, err := p.lockCapacity(tx); err != nil {
			return err
		}
		return renewLease(tx, key, claim, epoch)
	})
}

func renewLease(db *gorm.DB, key, claim string, epoch int64) error {
	result := execution(db, key).Where("claim = ? AND epoch = ? AND expires_at > "+clockMillis(db), claim, epoch).
		UpdateColumns(map[string]any{
			"expires_at":          gorm.Expr(clockMillis(db)+" + ?", leaseDuration.Milliseconds()),
			"platform_expires_at": gorm.Expr("CASE WHEN platform_digest IS NOT NULL AND platform_expires_at > "+clockMillis(db)+" THEN "+clockMillis(db)+" + ? ELSE platform_expires_at END", platformLifetime.Milliseconds()),
		})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrQueueReplaced
	}
	return nil
}

// Relinquish shortens the current lease after a worker stops unexpectedly.
func (p *PendingStore) Relinquish(ctx context.Context, key, claim string) error {
	epoch := p.currentEpoch(key, claim)
	if epoch == 0 {
		return nil
	}
	return execution(p.db.WithContext(ctx), key).Where("claim = ? AND epoch = ?", claim, epoch).UpdateColumn("expires_at", 0).Error
}

// Bound all retries to one heartbeat interval. The database checks the
// epoch and expiry again on each attempt, including after any lock wait.
func (p *PendingStore) heartbeat(parent context.Context, key, claim string, epoch int64) error {
	ctx, cancel := context.WithTimeout(parent, heartbeatInterval)
	defer cancel()
	for delay := 100 * time.Millisecond; ; delay = min(time.Second, delay*2) {
		err := p.renew(ctx, key, claim, epoch)
		if err == nil || errors.Is(err, ErrQueueReplaced) {
			return err
		}
		select {
		case <-ctx.Done():
			return errors.Join(ctx.Err(), err)
		case <-time.After(delay):
		}
	}
}

func (s *Session[T]) detachOwner(ctx context.Context, claim string, owner func(T) string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ctx.Err() == nil && s.hasActive && owner(s.active) == claim && s.cancelFn != nil {
		s.cancelFn(message.ErrExecutionLost)
	}
}

// WatchExecution only cancels the local observer. Native cancellation
// could otherwise reach an operation now being observed on another node.
func (s *Session[T]) WatchExecution(p *PendingStore, key, claim string, owner func(T) string) func(bool) {
	stopEdits := s.ServeEdits(p, key, claim, owner)
	ctx, stop := context.WithCancel(context.Background())
	go func() {
		ticker := time.NewTicker(heartbeatInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				epoch := p.currentEpoch(key, claim)
				if epoch == 0 {
					continue
				}
				if p.heartbeat(ctx, key, claim, epoch) != nil {
					s.detachOwner(ctx, claim, owner)
					return
				}
			}
		}
	}()
	return func(retire bool) {
		stop()
		stopEdits()
		if !retire {
			ctx, cancel := context.WithTimeout(context.Background(), heartbeatInterval)
			defer cancel()
			_ = p.Relinquish(ctx, key, claim)
		}
	}
}

// GuardInterrupted only permits settlement of an expired activation.
func GuardInterrupted(tx *gorm.DB, key, turn, claim string) error {
	return verifyActivation(tx, key, turn, claim, true)
}

// On MySQL acquire the session anchor before the FIFO, in the same order
// as lockQueueEdit. Always recheck expiration after obtaining both locks.
func verifyActivation(tx *gorm.DB, key, turn, claim string, expired bool) error {
	lock := clause.Locking{Strength: "UPDATE"}
	if tx.Name() == string(config.DatabaseDriverMySQL) {
		if err := lockExecution(tx, key); err != nil {
			return err
		}
	}
	current, err := readHeadClaim(tx.Clauses(lock), key, turn)
	if err != nil {
		return err
	}
	if current != claim {
		return ErrQueueReplaced
	}
	if tx.Name() == string(config.DatabaseDriverPostgres) {
		if err := lockExecution(tx, key); err != nil {
			return err
		}
	}
	return requireExecution(tx.Clauses(lock), key, turn, claim, expired)
}
func lockExecution(tx *gorm.DB, key string) error {
	lock := clause.Locking{Strength: "UPDATE"}
	var row turnqueueschema.ChatExecution
	err := execution(tx.Clauses(lock), key).Select("epoch").Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrQueueReplaced
	}
	return err
}

func requireExecution(tx *gorm.DB, key, turn, claim string, expired bool) error {
	op := " > "
	if expired {
		op = " <= "
	}
	var row turnqueueschema.ChatExecution
	err := execution(tx, key).Where("turn_id = ? AND claim = ? AND expires_at"+op+clockMillis(tx), turn, claim).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrQueueReplaced
	}
	return err
}
