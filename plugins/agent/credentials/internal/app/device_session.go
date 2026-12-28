package app

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/agent/credentials/api/codexoauth"
	"github.com/cocofhu/grasp/plugins/agent/credentials/api/crypto"
	"github.com/cocofhu/grasp/plugins/agent/credentials/internal/store"
)

const (
	githubDevice = "github"
	codexDevice  = "codex"
	// Longer than either provider timeout plus the GitHub account lookup.
	deviceLease = time.Minute
)

// Bind the encrypted request to its original row, owner and provider.
type deviceRequest struct {
	ID, Owner, Provider string
	Name, CredentialID  string
	DeviceCode          string
	Device              codexoauth.DeviceStart
}

type deviceSession struct {
	store.DeviceLogin
	request deviceRequest
	claimed bool
	missing error
}

func (s *CredentialService) startDevice(ctx context.Context, req deviceRequest, now time.Time, ttl, interval time.Duration, limit int) error {
	data, err := json.Marshal(req)
	if err != nil {
		return err
	}
	payload, err := crypto.Encrypt(string(data))
	if err != nil {
		return err
	}
	return s.rows.StartDevice(ctx, &store.DeviceLogin{
		ID: req.ID, Owner: req.Owner, Provider: req.Provider, Payload: payload, Interval: interval,
		NextPoll: now.Add(interval).UnixMilli(), ExpiresAt: now.Add(ttl).UnixMilli(),
	}, now.UnixMilli(), limit)
}

func (s *CredentialService) claimDevice(ctx context.Context, owner, provider, id string, now time.Time, missing error) (deviceSession, error) {
	row, err := s.rows.Device(ctx, owner, provider, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return deviceSession{}, missing
	}
	if err != nil {
		return deviceSession{}, err
	}
	if row.Owner != owner || row.ID != id {
		return deviceSession{}, missing
	}
	sess := deviceSession{DeviceLogin: row, missing: missing}
	if row.LeaseUntil > now.UnixMilli() {
		return sess, nil
	}
	if row.ExpiresAt <= now.UnixMilli() {
		return sess, s.rows.CancelDevice(ctx, owner, provider, id)
	}
	if row.NextPoll > now.UnixMilli() {
		return sess, nil
	}
	plain, err := crypto.Decrypt(row.Payload)
	if err != nil {
		return deviceSession{}, err
	}
	if err = json.Unmarshal([]byte(plain), &sess.request); err != nil {
		return deviceSession{}, err
	}
	if sess.request.ID != id || sess.request.Owner != owner || sess.request.Provider != provider {
		return deviceSession{}, missing
	}
	sess.Lease = uuid.NewString()
	sess.claimed, err = s.rows.ClaimDevice(ctx, row, now.UnixMilli(), now.Add(deviceLease).UnixMilli(), sess.Lease)
	return sess, err
}

func (s *CredentialService) finishDevice(ctx context.Context, sess deviceSession, now time.Time, terminal bool) error {
	sess.NextPoll = now.Add(sess.Interval).UnixMilli()
	ok, err := s.rows.FinishDevice(ctx, sess.DeviceLogin, terminal)
	if err != nil {
		return err
	}
	if !ok {
		return sess.missing
	}
	return nil
}

func (s deviceSession) remaining(now time.Time) int {
	return max(0, int(time.UnixMilli(s.ExpiresAt).Sub(now)/time.Second))
}
