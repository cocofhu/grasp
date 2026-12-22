package turnqueue

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/cocofhu/grasp/internal/config"
	turnqueueschema "github.com/cocofhu/grasp/plugins/conversation/queue/schema"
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

// Lease decisions use the clock on the primary. In particular, PostgreSQL
// CURRENT_TIMESTAMP is fixed at transaction start, before any lock waits.
func clockMillis(tx *gorm.DB) string {
	switch tx.Name() {
	case string(config.DatabaseDriverPostgres):
		return "CAST(EXTRACT(EPOCH FROM clock_timestamp()) * 1000 AS BIGINT)"
	case string(config.DatabaseDriverMySQL):
		return "CAST(UNIX_TIMESTAMP(CURRENT_TIMESTAMP(3)) * 1000 AS SIGNED)"
	default:
		return "CAST((julianday('now') - 2440587.5) * 86400000 AS INTEGER)"
	}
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
	db := p.db.WithContext(ctx)
	err := execution(db, key).Select("epoch").Where("turn_id = ? AND claim = ? AND expires_at > "+clockMillis(db), turn, claim).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return 0, ErrQueueReplaced
	}
	return row.Epoch, err
}

// transitionExecution is called after locking the FIFO, even for checkpoints
// that leave the payload unchanged. Nobody can reanimate an expired lease.
// Owners close a live epoch. Recovery may only replace a dead one.
func (p *PendingStore) transitionExecution(tx *gorm.DB, key string, before []turnqueueschema.ChatPendingTurn, after []PendingTurn, revoke bool) (int64, error) {
	var prev, next, turn string
	if len(before) > 0 && before[0].Started {
		prev = claimOf(before[0].Payload)
	}
	if len(after) > 0 && after[0].Started {
		next = claimOf(after[0].Payload)
		turn = after[0].ID
	}
	if prev == "" && next == "" {
		return 0, nil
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
	if next != "" && next != prev {
		if err := p.reserveExecution(tx, key); err != nil {
			return 0, err
		}
	}
	var now int64
	if err := tx.Raw("SELECT " + clockMillis(tx)).Scan(&now).Error; err != nil {
		return 0, err
	}
	if err := p.checkTransition(row, prev, next, now, revoke); err != nil {
		return 0, err
	}
	if prev == next {
		if row.TurnID != turn {
			return 0, ErrQueueReplaced
		}
		return row.Epoch, nil
	}
	if next == "" {
		return 0, execution(tx, key).Updates(map[string]any{"claim": nil, "turn_id": "", "expires_at": 0}).Error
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

// Renew and relinquish compare both identity and epoch, so a paused
// controller cannot extend or shorten its successor's execution window.
func (p *PendingStore) renew(ctx context.Context, key, claim string, epoch int64) error {
	db := p.db.WithContext(ctx)
	result := execution(db, key).Where("claim = ? AND epoch = ? AND expires_at > "+clockMillis(db), claim, epoch).
		UpdateColumn("expires_at", gorm.Expr(clockMillis(db)+" + ?", leaseDuration.Milliseconds()))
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
				attempt, cancel := context.WithTimeout(ctx, heartbeatInterval)
				err := p.renew(attempt, key, claim, epoch)
				cancel()
				if err == nil {
					continue
				}
				s.mu.Lock()
				if ctx.Err() == nil && s.hasActive && owner(s.active) == claim && s.cancelFn != nil {
					s.cancelFn()
				}
				s.mu.Unlock()
				return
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
		var row turnqueueschema.ChatExecution
		err := execution(tx.Clauses(lock), key).Select("epoch").Take(&row).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrQueueReplaced
		}
		if err != nil {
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
	return requireExecution(tx.Clauses(lock), key, turn, claim, expired)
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
