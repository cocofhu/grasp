package app

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"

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
	ID, Owner, Provider, Tenant string
	Name, CredentialID          string
	DeviceCode                  string
	Device                      codexoauth.DeviceStart
}

type deviceSession struct {
	store.DeviceLogin
	request deviceRequest
	claimed bool
	missing error
}

func (s *CredentialService) startDevice(ctx context.Context, req deviceRequest, now time.Time, ttl, interval time.Duration, limit int) error {
	if s.devices == nil {
		return errors.New("device login Redis is not connected")
	}
	req.Tenant = s.rows.TenantID(ctx)
	data, err := json.Marshal(req)
	if err != nil {
		return err
	}
	payload, err := crypto.Encrypt(string(data))
	if err != nil {
		return err
	}
	return s.devices.StartDevice(ctx, store.DeviceLogin{
		ID: req.ID, Owner: req.Owner, Provider: req.Provider, Payload: payload, Interval: interval,
		NextPoll: now.Add(interval).UnixMilli(), ExpiresAt: now.Add(ttl).UnixMilli(),
	}, now.UnixMilli(), limit)
}

func (s *CredentialService) claimDevice(ctx context.Context, owner, provider, id string, now time.Time, missing error) (deviceSession, error) {
	row, err := s.devices.Device(ctx, owner, provider, id)
	if err != nil {
		return deviceSession{}, err
	}
	if row.Owner != owner || row.ID != id || row.Provider != provider {
		return deviceSession{}, missing
	}
	sess := deviceSession{DeviceLogin: row, missing: missing}
	if row.LeaseUntil > now.UnixMilli() {
		return sess, nil
	}
	if row.ExpiresAt <= now.UnixMilli() {
		return sess, s.devices.CancelDevice(ctx, owner, provider, id, now.UnixMilli())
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
	if sess.request.Tenant != s.rows.TenantID(ctx) || sess.request.ID != id || sess.request.Owner != owner || sess.request.Provider != provider {
		return deviceSession{}, missing
	}
	sess.Lease = uuid.NewString()
	sess.claimed, err = s.devices.ClaimDevice(ctx, row, now.UnixMilli(), now.Add(deviceLease).UnixMilli(), sess.Lease)
	return sess, err
}

func (s *CredentialService) finishDevice(ctx context.Context, sess deviceSession, now time.Time, terminal bool) error {
	sess.NextPoll = now.Add(sess.Interval).UnixMilli()
	ok, err := s.devices.FinishDevice(ctx, sess.DeviceLogin, now.UnixMilli(), terminal)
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

// ConnectDeviceRedis is called once before accepting requests.
func (s *CredentialService) ConnectDeviceRedis(ctx context.Context, url string) (func(context.Context) error, error) {
	devices, err := store.OpenDevices(ctx, url, s.rows.TenantID(ctx))
	if err != nil {
		return nil, err
	}
	s.devices = devices
	return func(context.Context) error { return devices.Close() }, nil
}
