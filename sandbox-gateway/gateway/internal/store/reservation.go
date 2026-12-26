package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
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

// ValidateLabels rejects NUL in decoded keys and values while allowing literal escapes.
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

// Admission, explicit closure and deletion all serialize on the stored key.
func lockReservation(tx *gorm.DB, key string) error {
	return tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(?,0))", key).Error
}

// A separate READ COMMITTED statement after the lock observes a racing
// transaction's commit. Successful creates need no extra journal entry.
func (s *Store) withReservation(ctx context.Context, owner, name string, fn func(*gorm.DB, string) error) error {
	// The owner length unambiguously separates the two parts of the identity.
	// Use the same key for the lock, the sandbox and the closure record.
	key := fmt.Sprintf("closed/%x", sha256.Sum256(fmt.Appendf(nil, "%d:%s%s", len(owner), owner, name)))
	return s.sess(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockReservation(tx, key); err != nil {
			return err
		}
		return fn(tx, key)
	}, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
}

// Both admission and closure must check the same pair under the reservation
// lock, including guests still provisioning or awaiting confirmed deletion.
func reservationPresent(tx *gorm.DB, key string) (bool, error) {
	var present bool
	err := tx.Raw("SELECT EXISTS (SELECT 1 FROM sandboxes WHERE reservation_key = ?)", key).Scan(&present).Error
	return present, err
}

func reservationClosed(tx *gorm.DB, key string) (bool, error) {
	var closed bool
	err := tx.Raw("SELECT EXISTS (SELECT 1 FROM gateway_state WHERE name = ?)", key).Scan(&closed).Error
	return closed, err
}

func (s *Store) recordClosure(tx *gorm.DB, key string) error {
	body := ""
	if s.C != nil {
		body = s.C.Encode(key, body)
	}
	res := tx.Exec("INSERT INTO gateway_state(name,body,revision) VALUES(?, ?, ?) ON CONFLICT DO NOTHING", key, body, rand.Text())
	if res.Error != nil || res.RowsAffected == 1 {
		return res.Error
	}
	// A skipped insert is only idempotent if the marker actually exists.
	closed, err := reservationClosed(tx, key)
	if err != nil || closed {
		return err
	}
	return errors.New("reservation closure was not recorded")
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
		present, err = reservationPresent(tx, key)
		if err != nil || present {
			return err
		}
		return s.recordClosure(tx, key)
	})
	return err == nil && !present, err
}
