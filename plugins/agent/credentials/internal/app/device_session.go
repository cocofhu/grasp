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
	// Keep the expired status visible to the next poll without allowing
	// a provider request after the code expires.
	deviceGrace = 2 * time.Minute
)

// Bind the encrypted request to its original row, owner and provider.
type deviceRequest struct {
	ID, Owner, Provider, Tenant string
	Name, CredentialID          string
	DeviceCode                  string
	Device                      codexoauth.DeviceStart
	Revision                    uint64
	Result                      *deviceAuthorization
}

type deviceAuthorization struct {
	Token, Login string
	NewID        string
	Scopes       []string
	Codex        codexoauth.Tokens
}

type deviceSession struct {
	store.DeviceLogin
	request deviceRequest
	claimed bool
	missing error
}

func (req deviceRequest) encrypted() (string, error) {
	data, err := json.Marshal(req)
	if err != nil {
		return "", err
	}
	return crypto.Encrypt(string(data))
}

func (s *CredentialService) startDevice(ctx context.Context, req deviceRequest, now time.Time, ttl, interval time.Duration, limit int) error {
	if s.devices == nil {
		return errors.New("device login Redis is not connected")
	}
	req.Tenant = s.rows.TenantID(ctx)
	payload, err := req.encrypted()
	if err != nil {
		return err
	}
	return s.devices.StartDevice(ctx, store.DeviceLogin{
		ID: req.ID, Owner: req.Owner, Provider: req.Provider, Payload: payload, Interval: interval,
		NextPoll: now.Add(interval).UnixMilli(), ExpiresAt: now.Add(ttl).UnixMilli(), CollectAt: now.Add(ttl + deviceGrace).UnixMilli(),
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
	sess.LeaseUntil = now.Add(deviceLease).UnixMilli()
	sess.claimed, err = s.devices.ClaimDevice(ctx, row, now.UnixMilli(), sess.LeaseUntil, sess.Lease)
	return sess, err
}

// Save the exchange before attempting SQL. A new lease holder can finish
// the write after a crash without redeeming the same provider code twice.
func (s *CredentialService) stageDevice(ctx context.Context, sess *deviceSession, now func() time.Time, result deviceAuthorization) error {
	if sess.request.Result != nil {
		return nil
	}
	if sess.request.CredentialID == "" {
		result.NewID = "cred-" + uuid.NewString()
	}
	sess.request.Result = &result
	sess.request.DeviceCode = ""
	sess.request.Device = codexoauth.DeviceStart{}
	payload, err := sess.request.encrypted()
	if err != nil {
		return err
	}
	sess.Payload = payload
	sess.ExpiresAt = now().Add(deviceGrace).UnixMilli()
	sess.CollectAt = sess.ExpiresAt
	// Retry the fenced write only, never the one-use token exchange.
	for delay := 50 * time.Millisecond; ; delay = min(2*delay, time.Second) {
		ok, err := s.devices.StageDevice(ctx, sess.DeviceLogin, now().UnixMilli())
		if err == nil {
			if !ok {
				return sess.missing
			}
			return nil
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(delay):
		}
	}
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
