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
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/rs/zerolog/log"
)

type Cluster struct {
	DB     *sql.DB
	Routes *Routes
	cache  *redis.Client
	prefix string
	seal   cipher.AEAD
	// The nesting order is sweep -> lifecycle -> provider. Separate budgets
	// leave capacity for each nested operation and ordinary database writes.
	sweeps, lifecycles, probes, providers, renewals chan struct{}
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

func newCache(url string) (*redis.Client, error) {
	options, err := redis.ParseURL(url)
	if err != nil {
		return nil, errors.New("invalid gateway redis URL")
	}
	options.MaxRetries = -1
	options.ContextTimeoutEnabled = true
	options.DialTimeout = 2 * time.Second
	return redis.NewClient(options), nil
}

func Open(db *sql.DB, owner, url, key string) (*Cluster, error) {
	c, err := NewJournal(db, owner, key)
	if err != nil {
		return nil, err
	}
	c.cache, err = newCache(url)
	if err != nil {
		return nil, err
	}
	c.Routes = newRoutes(c.cache, c.prefix)
	c.sweeps = make(chan struct{}, 2)
	c.lifecycles = make(chan struct{}, 8)
	// Even if all foreground lifecycle slots hold long-running creates,
	// another sandbox can still be recovered on this replica.
	c.probes = make(chan struct{}, 2)
	// Split the existing provider budget. Even when ordinary requests
	// saturate their slots, each renewal worker can hold one guard.
	c.providers = make(chan struct{}, 4)
	c.renewals = make(chan struct{}, RenewalSlots)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err = c.cache.Ping(ctx).Err(); err == nil {
		err = initializeMode(ctx, db, keyCheck, c.Encode(keyCheck, keyCheck))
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

const (
	keyCheck  = "gateway/state-key/v1"
	plainMode = "gateway/plain/v1"
)

// ClaimPlain reserves the storage format before admitting traffic. Checking
// for the absence of an encryption marker alone races an encrypted first boot.
func ClaimPlain(ctx context.Context, db *sql.DB) error {
	return initializeMode(ctx, db, plainMode, "plain")
}

// A single transaction chooses the installation format even when two first
// starts race on an empty database. Existing plaintext rows can only be
// claimed by a plaintext process. Neither marker is removed by sandbox GC.
func initializeMode(ctx context.Context, db *sql.DB, mode, body string) error {
	var exists bool
	if err := db.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM gateway_state WHERE name=$1)", mode).Scan(&exists); err != nil || exists {
		return err
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err = tx.ExecContext(ctx, "LOCK TABLE sandboxes, gateway_state IN SHARE ROW EXCLUSIVE MODE"); err != nil {
		return err
	}
	var claimed, hasJournal, hasSandboxes bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM gateway_state WHERE name=$1),
   EXISTS (SELECT 1 FROM gateway_state), EXISTS (SELECT 1 FROM sandboxes)`, mode).Scan(&claimed, &hasJournal, &hasSandboxes); err != nil {
		return err
	}
	if claimed {
		return nil
	}
	if mode == plainMode && hasJournal {
		return errEncryptedStore
	}
	if mode == keyCheck && (hasSandboxes || hasJournal) {
		return errors.New("enabling shared gateway state requires an empty database with no plaintext installation")
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO gateway_state(name,body,revision) VALUES($1,$2,$3)", mode, body, rand.Text()); err != nil {
		return err
	}
	return tx.Commit()
}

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

var errEncryptedStore = errors.New("encrypted gateway database requires SBGW_STATE_KEY and SBGW_REDIS_URL")

// CheckPlain is a read-only check. ClaimPlain is required before serving writes.
func CheckPlain(ctx context.Context, db *sql.DB) error {
	var exists bool
	if err := db.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM gateway_state WHERE name=$1)", keyCheck).Scan(&exists); err != nil {
		return err
	}
	if exists {
		return errEncryptedStore
	}
	return nil
}

// Guard bounds both request work and any asynchronous handoff. Lifetime
// outlives the initiating HTTP request, but never the database lock.
type Guard struct {
	Context  context.Context
	Lifetime context.Context
	Release  func()
}

func (c *Cluster) Lock(ctx context.Context, name string) (*Guard, error) {
	return c.acquire(ctx, name, true)
}

// TryLock returns a nil guard without an error when the resource is busy.
func (c *Cluster) TryLock(ctx context.Context, name string) (*Guard, error) {
	return c.acquire(ctx, name, false)
}

const RenewalSlots = 8

// TryRenewal uses the same Redis and PostgreSQL keys as a foreground
// provider operation. Only the local admission limit is independent.
func (c *Cluster) TryRenewal(ctx context.Context, id string) (*Guard, error) {
	return c.acquireSlot(ctx, "provider/"+id, false, c.renewals)
}

func (c *Cluster) acquire(ctx context.Context, name string, wait bool) (*Guard, error) {
	slots := c.lifecycles
	switch {
	case strings.HasPrefix(name, "provider/"):
		slots = c.providers
	case name == "orphan-gc" || name == "reconcile":
		slots = c.sweeps
	case !wait:
		slots = c.probes
	}
	return c.acquireSlot(ctx, name, wait, slots)
}

func (c *Cluster) acquireSlot(ctx context.Context, name string, wait bool, slots chan struct{}) (*Guard, error) {
	key, token := c.prefix+"lock:"+name, rand.Text()
	bounded, stop := context.WithTimeout(ctx, 55*time.Second)
	defer stop()
	delay := 100 * time.Millisecond
	for {
		if err := bounded.Err(); err != nil {
			return nil, err
		}
		select {
		case slots <- struct{}{}:
			guard, err := c.tryHold(ctx, bounded, key, token, slots)
			if guard != nil {
				return guard, nil
			}
			<-slots
			if err != nil {
				return nil, err
			}
		default:
		}
		if !wait {
			return nil, nil
		}
		select {
		case <-bounded.Done():
			return nil, bounded.Err()
		case <-time.After(delay):
			delay = min(2*delay, time.Second)
		}
	}
}

func (c *Cluster) tryHold(ctx, bounded context.Context, key, token string, slots chan struct{}) (*Guard, error) {
	ok, err := c.cache.SetNX(bounded, key, token, 30*time.Second).Result()
	if err != nil || !ok {
		return nil, err
	}
	// BeginTx must remain live after an HTTP 202, but waiting for an available
	// connection or an advisory lock must respect the acquisition deadline.
	life, cancel := context.WithCancel(context.Background())
	detach := context.AfterFunc(bounded, cancel)
	tx, err := c.DB.BeginTx(life, nil)
	var held bool
	if err == nil {
		err = tx.QueryRowContext(bounded, "SELECT pg_try_advisory_xact_lock(hashtextextended($1,0))", key).Scan(&held)
	}
	if !detach() {
		err = bounded.Err()
	}
	if err != nil || !held {
		cancel()
		if tx != nil {
			_ = tx.Rollback()
		}
		c.release(key, token)
		return nil, err
	}
	request, stop := context.WithCancel(ctx)
	heartbeat, stopHeartbeat := context.WithCancel(life)
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer stopHeartbeat()
		tick := time.NewTicker(8 * time.Second)
		defer tick.Stop()
		for {
			select {
			case <-heartbeat.Done():
				return
			case <-tick.C:
				if !c.heartbeat(heartbeat, tx, key, token) {
					if heartbeat.Err() == nil {
						stop()
						cancel()
					}
					return
				}
			}
		}
	}()
	return &Guard{Context: request, Lifetime: life, Release: sync.OnceFunc(func() {
		stopHeartbeat()
		<-done
		stop()
		_ = tx.Rollback()
		cancel()
		c.release(key, token)
		<-slots
	})}, nil
}

// PostgreSQL owns exclusion even if Redis restarts. Recreate a missing
// accelerator key only after checking the database and never replace a peer.
func (c *Cluster) heartbeat(ctx context.Context, tx *sql.Tx, key, token string) bool {
	check, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	if _, err := tx.ExecContext(check, "SELECT 1"); err != nil {
		if ctx.Err() == nil {
			log.Error().Msg("lost PostgreSQL gateway lock, cancelling operation")
		}
		return false
	}
	renewed, err := c.cache.Eval(check, renew, []string{key}, token).Int()
	if ctx.Err() == nil && (err != nil || renewed == 0) {
		log.Warn().Msg("gateway Redis lock renewal failed, retaining PostgreSQL lock")
	}
	return true
}

const renew = `local v = redis.call('get',KEYS[1])
if not v then redis.call('psetex',KEYS[1],30000,ARGV[1]) return 1 end
if v == ARGV[1] then return redis.call('pexpire',KEYS[1],30000) end
return 0`

// Periodic skips overlapping runs even when a previous run exceeds its
// interval. A busy sweep must not claim the next interval.
func (c *Cluster) Periodic(ctx context.Context, name string, interval time.Duration, run func(context.Context)) {
	if c == nil {
		run(ctx)
		return
	}
	guard, err := c.TryLock(ctx, name)
	if err != nil {
		log.Warn().Err(err).Str("task", name).Msg("acquire periodic gateway lock")
		return
	}
	if guard == nil {
		return
	}
	defer guard.Release()
	if c.Due(guard.Context, name, interval) {
		run(guard.Context)
	}
}

func (c *Cluster) release(key, token string) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = c.cache.Eval(ctx, "if redis.call('get',KEYS[1])==ARGV[1] then return redis.call('del',KEYS[1]) end", []string{key}, token).Err()
}

// RenewalRemaining returns the remaining time on successful lease updates.
// A cache miss prioritizes a probe. The provider remains authoritative.
func (c *Cluster) RenewalRemaining(ctx context.Context, revisions []string) map[string]time.Duration {
	pipe := c.cache.Pipeline()
	commands := make(map[string]*redis.DurationCmd, len(revisions))
	for _, rev := range revisions {
		commands[rev] = pipe.PTTL(ctx, c.prefix+"renewed:"+rev)
	}
	if _, err := pipe.Exec(ctx); err != nil {
		return nil
	}
	ttl := make(map[string]time.Duration, len(commands))
	for rev, cmd := range commands {
		ttl[rev] = max(0, cmd.Val())
	}
	return ttl
}

// RecordRenewal runs under the same provider guard as the successful POST.
func (c *Cluster) RecordRenewal(ctx context.Context, revision string, lease time.Duration) error {
	return c.cache.Set(ctx, c.prefix+"renewed:"+revision, "1", lease).Err()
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

// SweepStart seeks past the last attempted ID, even if the record has
// since been removed. The store orders IDs by descending byte value.
func (c *Cluster) SweepStart(ctx context.Context, name string, ids []string) int {
	if c == nil || len(ids) < 2 {
		return 0
	}
	last, err := c.cache.Get(ctx, c.prefix+"cursor:"+name).Result()
	if err != nil {
		return 0
	}
	return SweepAfter(ids, last)
}

// SweepAfter resumes a descending inventory past the prior attempt,
// including when the attempted row has since disappeared.
func SweepAfter(ids []string, last string) int {
	if len(ids) == 0 || last == "" {
		return 0
	}
	return sort.Search(len(ids), func(i int) bool { return ids[i] < last }) % len(ids)
}

func (c *Cluster) FinishSweep(ctx context.Context, name, last string) {
	if c == nil || last == "" {
		return
	}
	// A scan typically yields because its deadline expired. Bound this
	// independent checkpoint. A lost cursor affects order only.
	bounded, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
	defer cancel()
	if err := c.cache.Set(bounded, c.prefix+"cursor:"+name, last, 0).Err(); err != nil {
		log.Warn().Err(err).Str("sweep", name).Msg("could not checkpoint recovery scan")
	}
}
