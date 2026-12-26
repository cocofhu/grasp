package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"gorm.io/gorm"
)

const (
	managedLabel     = "grasp.managed"
	reservationLabel = "grasp.name"
)

var ErrClosedReservation = errors.New("sandbox reservation already closed")
var ErrDuplicateReservation = errors.New("sandbox reservation already assigned")
var ErrInvalidLabel = errors.New("sandbox labels and reservation identity must not contain NUL")

// ValidateLabels checks decoded strings because PostgreSQL jsonb rejects NUL
// even in labels unrelated to the reservation identity.
func ValidateLabels(labels map[string]string) error {
	for key, value := range labels {
		if strings.ContainsRune(key, '\x00') || strings.ContainsRune(value, '\x00') {
			return ErrInvalidLabel
		}
	}
	return nil
}

func validateReservationIdentity(owner, name string) error {
	if owner == "" || name == "" {
		return errors.New("missing reservation identity")
	}
	return ValidateLabels(map[string]string{managedLabel: owner, reservationLabel: name})
}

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

// Both admission and closure must check the same pair under the reservation
// lock, including guests still provisioning or awaiting confirmed deletion.
func reservationPresent(tx *gorm.DB, owner, name string) (bool, error) {
	labels, err := json.Marshal(map[string]string{managedLabel: owner, reservationLabel: name})
	if err != nil {
		return false, err
	}
	var present bool
	err = tx.Raw("SELECT EXISTS (SELECT 1 FROM sandboxes WHERE NULLIF(labels,'')::jsonb @> ?::jsonb)", string(labels)).Scan(&present).Error
	return present, err
}

// CloseReservation atomically records a durable refusal for a missing
// reservation. Existing guests remain eligible for Server adoption.
func (s *Store) CloseReservation(ctx context.Context, owner, name string) (bool, error) {
	if err := validateReservationIdentity(owner, name); err != nil {
		return false, err
	}
	if err := s.Prepare(ctx); err != nil {
		return false, err
	}
	var present bool
	err := s.withReservation(ctx, owner, name, func(tx *gorm.DB, key string) error {
		var err error
		present, err = reservationPresent(tx, owner, name)
		if err != nil || present {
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
