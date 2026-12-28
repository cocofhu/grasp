package store

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"time"

	"github.com/redis/go-redis/v9"
)

// Devices holds one bounded, expiring Redis value per installation, provider
// and owner. Each authorization request inside is independently encrypted.
type Devices struct {
	client *redis.Client
	prefix string
}

type DeviceLogin struct {
	ID, Owner, Provider, Payload    string
	Interval                        time.Duration
	NextPoll, ExpiresAt, LeaseUntil int64
	Lease                           string
	CollectAt                       int64
}

func OpenDevices(ctx context.Context, url, tenant string) (*Devices, error) {
	if url == "" {
		return nil, errors.New("GRASP_REDIS_URL is required for device login")
	}
	if tenant == "" {
		return nil, errors.New("missing installation identity for device login")
	}
	opts, err := redis.ParseURL(url)
	if err != nil {
		return nil, errors.New("invalid GRASP_REDIS_URL")
	}
	opts.MaxRetries = -1
	opts.ContextTimeoutEnabled = true
	client := redis.NewClient(opts)
	probe, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if err := client.Ping(probe).Err(); err != nil {
		_ = client.Close()
		return nil, errors.New("cannot connect to Redis for device login, check GRASP_REDIS_URL")
	}
	return &Devices{client: client, prefix: "grasp:" + tenant + ":device:"}, nil
}

func (s *Devices) Close() error { return s.client.Close() }

func (s *Devices) key(owner, provider string) string {
	return s.prefix + provider + ":" + base64.RawURLEncoding.EncodeToString([]byte(owner))
}

type sessions map[string]DeviceLogin

func loadSessions(ctx context.Context, client redis.Cmdable, key string) (sessions, error) {
	data, err := client.Get(ctx, key).Bytes()
	if errors.Is(err, redis.Nil) {
		return sessions{}, nil
	}
	if err != nil {
		return nil, err
	}
	var rows sessions
	if err = json.Unmarshal(data, &rows); err != nil || rows == nil {
		return nil, errors.New("invalid Redis device login data")
	}
	return rows, nil
}

// WATCH retries only a conflicting write. No connection is held during OAuth
// requests. A lease may outlive the code while its last exchange completes.
func (s *Devices) change(ctx context.Context, owner, provider string, now int64, edit func(sessions) bool) (bool, error) {
	key := s.key(owner, provider)
	for range 16 {
		changed := false
		err := s.client.Watch(ctx, func(tx *redis.Tx) error {
			rows, err := loadSessions(ctx, tx, key)
			if err != nil {
				return err
			}
			if !edit(rows) {
				return nil
			}
			changed = true
			var until int64
			for id, row := range rows {
				end := max(row.ExpiresAt, row.LeaseUntil, row.CollectAt)
				if end <= now {
					delete(rows, id)
				}
				until = max(until, end)
			}
			data, err := json.Marshal(rows)
			if err != nil {
				return err
			}
			_, err = tx.TxPipelined(ctx, func(p redis.Pipeliner) error {
				if len(rows) == 0 {
					p.Del(ctx, key)
				} else {
					p.Set(ctx, key, data, time.Duration(until-now)*time.Millisecond)
				}
				return nil
			})
			return err
		}, key)
		if !errors.Is(err, redis.TxFailedErr) {
			return changed, err
		}
	}
	return false, redis.TxFailedErr
}

func (s *Devices) StartDevice(ctx context.Context, row DeviceLogin, now int64, limit int) error {
	_, err := s.change(ctx, row.Owner, row.Provider, now, func(rows sessions) bool {
		if len(rows) >= limit {
			var oldest DeviceLogin
			for _, r := range rows {
				if oldest.ID == "" || max(r.ExpiresAt, r.LeaseUntil) < max(oldest.ExpiresAt, oldest.LeaseUntil) {
					oldest = r
				}
			}
			delete(rows, oldest.ID)
		}
		rows[row.ID] = row
		return true
	})
	return err
}

func (s *Devices) Device(ctx context.Context, owner, provider, id string) (DeviceLogin, error) {
	rows, err := loadSessions(ctx, s.client, s.key(owner, provider))
	return rows[id], err
}

func (s *Devices) ClaimDevice(ctx context.Context, row DeviceLogin, now, until int64, lease string) (bool, error) {
	return s.change(ctx, row.Owner, row.Provider, now, func(rows sessions) bool {
		r, ok := rows[row.ID]
		if !ok || r.Payload != row.Payload || r.NextPoll > now || r.LeaseUntil > now || r.ExpiresAt <= now {
			return false
		}
		r.Lease, r.LeaseUntil = lease, until
		rows[row.ID] = r
		return true
	})
}

// StageDevice replaces the one-use code with an encrypted authorization
// result. A repeat after a lost EXEC reply is safe under the same lease.
func (s *Devices) StageDevice(ctx context.Context, row DeviceLogin, now int64) (bool, error) {
	return s.change(ctx, row.Owner, row.Provider, now, func(rows sessions) bool {
		current, ok := rows[row.ID]
		if !ok || current.Lease != row.Lease || current.LeaseUntil <= now {
			return false
		}
		rows[row.ID] = row
		return true
	})
}

func (s *Devices) FinishDevice(ctx context.Context, row DeviceLogin, now int64, terminal bool) (bool, error) {
	return s.change(ctx, row.Owner, row.Provider, now, func(rows sessions) bool {
		if rows[row.ID].Lease != row.Lease {
			return false
		}
		if terminal {
			delete(rows, row.ID)
		} else {
			row.Lease, row.LeaseUntil = "", 0
			rows[row.ID] = row
		}
		return true
	})
}

func (s *Devices) CancelDevice(ctx context.Context, owner, provider, id string, now int64) error {
	_, err := s.change(ctx, owner, provider, now, func(rows sessions) bool {
		if _, ok := rows[id]; !ok {
			return false
		}
		delete(rows, id)
		return true
	})
	return err
}
