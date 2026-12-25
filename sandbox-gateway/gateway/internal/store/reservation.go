package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"gorm.io/gorm"
)

const (
	managedLabel     = "grasp.managed"
	reservationLabel = "grasp.name"
)

var ErrClosedReservation = errors.New("sandbox reservation already closed")

// Serialize the absence check with admission on every replica. A separate
// READ COMMITTED statement after the lock observes a racing transaction's
// commit. Successful creates need no extra journal entry.
func (s *Store) withReservation(ctx context.Context, owner, name string, fn func(*gorm.DB, string) error) error {
	key := fmt.Sprintf("closed/%x", sha256.Sum256(fmt.Appendf(nil, "%d:%s%s", len(owner), owner, name)))
	return s.sess(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(?,0))", key).Error; err != nil {
			return err
		}
		return fn(tx, key)
	}, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
}

// CloseReservation atomically records a durable refusal for a missing
// reservation. Existing guests remain eligible for Server adoption.
func (s *Store) CloseReservation(ctx context.Context, owner, name string) (bool, error) {
	if owner == "" || name == "" {
		return false, errors.New("missing reservation identity")
	}
	if err := s.Prepare(ctx); err != nil {
		return false, err
	}
	labels, err := json.Marshal(map[string]string{managedLabel: owner, reservationLabel: name})
	if err != nil {
		return false, err
	}
	var present bool
	err = s.withReservation(ctx, owner, name, func(tx *gorm.DB, key string) error {
		if err := tx.Raw("SELECT EXISTS (SELECT 1 FROM sandboxes WHERE NULLIF(labels,'')::jsonb @> ?::jsonb)", string(labels)).Scan(&present).Error; err != nil || present {
			return err
		}
		body := ""
		if s.C != nil {
			body = s.C.Encode(key, body)
		}
		return tx.Exec("INSERT INTO gateway_state(name,body,revision) VALUES(?, ?, ?) ON CONFLICT DO NOTHING", key, body, rand.Text()).Error
	})
	return err == nil && !present, err
}
