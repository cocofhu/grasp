// Package cluster coordinates the replicas of one gateway installation.
package cluster

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

type Cluster struct {
	DB     *sql.DB
	cache  *redis.Client
	prefix string
	seal   cipher.AEAD
}

func NewJournal(db *sql.DB, owner, key string) (*Cluster, error) {
	raw, err := base64.StdEncoding.DecodeString(key)
	if err != nil || len(raw) != 32 || owner == "" {
		return nil, errors.New("expected a stable installation and a base64 32-byte gateway key")
	}
	block, err := aes.NewCipher(raw)
	if err != nil {
		return nil, err
	}
	seal, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, err
	}
	return &Cluster{DB: db, prefix: "gateway:" + owner + ":", seal: seal}, nil
}

func Open(db *sql.DB, owner, url, key string) (*Cluster, error) {
	c, err := NewJournal(db, owner, key)
	if err != nil {
		return nil, err
	}
	options, err := redis.ParseURL(url)
	if err != nil {
		return nil, errors.New("invalid gateway redis URL")
	}
	options.MaxRetries = -1
	options.ContextTimeoutEnabled = true
	options.DialTimeout = 2 * time.Second
	c.cache = redis.NewClient(options)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// Concurrent first starts may race. Only the first insert wins, and every
	// replica must then authenticate that same installation-bound record.
	if err = c.cache.Ping(ctx).Err(); err == nil {
		_, err = c.DB.ExecContext(ctx, "INSERT INTO gateway_state(name,body,revision) VALUES($1,$2,$3) ON CONFLICT DO NOTHING", keyCheck, c.Encode(keyCheck, keyCheck), rand.Text())
	}
	if err == nil {
		err = c.Ready(ctx)
	}
	if err != nil {
		c.Close()
		return nil, err
	}
	return c, nil
}

const keyCheck = "gateway/state-key/v1"

func (c *Cluster) Close() { _ = c.cache.Close() }
func (c *Cluster) Ready(ctx context.Context) error {
	value, _, err := c.Read(ctx, keyCheck)
	if err != nil {
		return fmt.Errorf("verify gateway state key: %w", err)
	}
	if value != keyCheck {
		return errors.New("invalid gateway state key verification record")
	}
	return c.cache.Ping(ctx).Err()
}
func (c *Cluster) Encode(name, plain string) string {
	return base64.StdEncoding.EncodeToString(c.seal.Seal(nil, nil, []byte(plain), []byte(c.prefix+name)))
}
func (c *Cluster) Decode(name, encoded string) (string, error) {
	b, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return "", err
	}
	plain, err := c.seal.Open(nil, nil, b, []byte(c.prefix+name))
	if err != nil {
		return "", errors.New("gateway record authentication failed")
	}
	return string(plain), nil
}

// Keep the database lock until release even during a Redis restart. The
// transaction only owns the lock. Journal writes commit before provider calls.
func (c *Cluster) Lock(ctx context.Context, name string) (func(), error) {
	return c.acquire(ctx, name, true)
}

// TryLock attempts both coordination layers once. A nil release and nil error
// mean that a lifecycle operation already owns the resource.
func (c *Cluster) TryLock(ctx context.Context, name string) (func(), error) {
	return c.acquire(ctx, name, false)
}

func (c *Cluster) acquire(ctx context.Context, name string, wait bool) (func(), error) {
	key, token := c.prefix+"lock:"+name, rand.Text()
	bounded, stop := context.WithTimeout(ctx, 55*time.Second)
	defer stop()
	for {
		if err := bounded.Err(); err != nil {
			return nil, err
		}
		ok, err := c.cache.SetNX(bounded, key, token, 30*time.Second).Result()
		if err != nil {
			return nil, err
		}
		if ok {
			tx, e := c.DB.BeginTx(context.Background(), nil)
			var held bool
			if e == nil {
				e = tx.QueryRowContext(bounded, "SELECT pg_try_advisory_xact_lock(hashtextextended($1,0))", key).Scan(&held)
			}
			if e == nil && held {
				done, stopped := make(chan struct{}), make(chan struct{})
				go func() {
					defer close(stopped)
					tick := time.NewTicker(8 * time.Second)
					defer tick.Stop()
					for {
						select {
						case <-done:
							return
						case <-tick.C:
							check, cancel := context.WithTimeout(context.Background(), 4*time.Second)
							_, ping := tx.ExecContext(check, "SELECT 1")
							if ping != nil {
								// Never continue provider work after losing the fencing connection.
								panic("gateway lost PostgreSQL coordination connection")
							}
							_ = c.cache.Eval(check, renew, []string{key}, token).Err()
							cancel()
						}
					}
				}()
				return func() { close(done); <-stopped; _ = tx.Rollback(); c.release(key, token) }, nil
			}
			if tx != nil {
				_ = tx.Rollback()
			}
			c.release(key, token)
			if e != nil {
				return nil, e
			}
		}
		if !wait {
			return nil, nil
		}
		select {
		case <-bounded.Done():
			return nil, bounded.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}

const renew = "if redis.call('get',KEYS[1])==ARGV[1] then return redis.call('pexpire',KEYS[1],30000) end"

func (c *Cluster) release(key, token string) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = c.cache.Eval(ctx, "if redis.call('get',KEYS[1])==ARGV[1] then return redis.call('del',KEYS[1]) end", []string{key}, token).Err()
}

// Every replica offers to run periodic work. Only one starts each interval.
func (c *Cluster) Due(ctx context.Context, name string, interval time.Duration) bool {
	ok, err := c.cache.SetNX(ctx, c.prefix+"due:"+name, "1", interval).Result()
	return err == nil && ok
}

func (c *Cluster) Read(ctx context.Context, name string) (string, string, error) {
	var body, rev string
	err := c.DB.QueryRowContext(ctx, "SELECT body,revision FROM gateway_state WHERE name=$1", name).Scan(&body, &rev)
	if err != nil {
		return "", "", err
	}
	value, err := c.Decode(name, body)
	return value, rev, err
}

func (c *Cluster) Write(ctx context.Context, name, old, plain string) (string, error) {
	rev := rand.Text()
	var res sql.Result
	var err error
	if old == "" {
		res, err = c.DB.ExecContext(ctx, "INSERT INTO gateway_state(name,body,revision) VALUES($1,$2,$3) ON CONFLICT DO NOTHING", name, c.Encode(name, plain), rev)
	} else {
		res, err = c.DB.ExecContext(ctx, "UPDATE gateway_state SET body=$2,revision=$3 WHERE name=$1 AND revision=$4", name, c.Encode(name, plain), rev, old)
	}
	if err != nil {
		return "", err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return "", fmt.Errorf("stale gateway revision for %s", name)
	}
	return rev, nil
}
func (c *Cluster) Delete(ctx context.Context, name, rev string) error {
	res, err := c.DB.ExecContext(ctx, "DELETE FROM gateway_state WHERE name=$1 AND revision=$2", name, rev)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return errors.New("stale gateway deletion")
	}
	return nil
}
