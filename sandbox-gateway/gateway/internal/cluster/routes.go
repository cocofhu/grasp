package cluster

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"time"

	"github.com/redis/go-redis/v9"
)

// Routes identifies this Gateway process within an installation. Docker uses
// the same route leases without enabling the shared provider journal.
type Routes struct {
	cache         *redis.Client
	prefix, owner string
	peers         map[string]string
	ttl           time.Duration
}

func newRoutes(cache *redis.Client, prefix string) *Routes {
	return &Routes{cache: cache, prefix: prefix + "runner:", owner: rand.Text(), ttl: 30 * time.Second}
}

// OpenRoutes opens a dedicated client for a single Docker Gateway.
func OpenRoutes(ctx context.Context, installation, url string) (*Routes, error) {
	cache, err := newCache(url)
	if err != nil {
		return nil, err
	}
	r := newRoutes(cache, "gateway:"+installation+":")
	if err = r.Ready(ctx); err != nil {
		r.Close()
		return nil, err
	}
	return r, nil
}

func (r *Routes) Close() { _ = r.cache.Close() }

var errRoutes = errors.New("gateway Runner routes unavailable")

func (r *Routes) Ready(ctx context.Context) error {
	if r == nil {
		return errRoutes
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	return r.cache.Ping(ctx).Err()
}

func (r *Routes) key(pool, instance string) string {
	// Pool IDs cannot contain a colon.
	return r.prefix + pool + ":" + instance
}

type runnerRecord struct {
	Pool       string `json:"pool"`
	Instance   string `json:"instance"`
	Binding    string `json:"binding"`
	Owner      string `json:"owner"`
	Connection string `json:"connection"`
}

// RunnerLease captures a single successful registration. Binding identifies
// a launch and survives reconnects. Connection is fresh for every WebSocket.
type RunnerLease struct {
	routes *Routes
	record runnerRecord
}

func (l *RunnerLease) key() string { return l.routes.key(l.record.Pool, l.record.Instance) }

func (l *RunnerLease) value() string {
	b, _ := json.Marshal(l.record) // Only string fields.
	return string(b)
}

// Claim is the sole writer allowed to create a missing route. The caller
// holds the launch's lifecycle guard through local installation.
func (r *Routes) Claim(ctx context.Context, pool, instance, binding string) (*RunnerLease, error) {
	if r == nil || pool == "" || instance == "" || binding == "" {
		return nil, errRoutes
	}
	l := &RunnerLease{r, runnerRecord{Pool: pool, Instance: instance, Binding: binding, Owner: r.owner, Connection: rand.Text()}}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if err := r.cache.Set(ctx, l.key(), l.value(), r.ttl).Err(); err != nil {
		return nil, err
	}
	return l, nil
}

// Current fails closed on expiry, takeover and Redis errors.
func (l *RunnerLease) Current(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	v, err := l.routes.cache.Get(ctx, l.key()).Result()
	return err == nil && v == l.value()
}

// Compare the entire immutable record, including both owner and connection,
// in the same Redis command as the mutation. Never refresh a missing key.
const mutateRunner = `
if redis.call('GET',KEYS[1]) ~= ARGV[1] then return 0 end
if ARGV[2] == '0' then return redis.call('DEL',KEYS[1]) end
return redis.call('PEXPIRE',KEYS[1],ARGV[2])`

func (l *RunnerLease) mutate(ctx context.Context, ttl time.Duration) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	return l.routes.cache.Eval(ctx, mutateRunner, []string{l.key()}, l.value(), ttl.Milliseconds()).Bool()
}

func (l *RunnerLease) Renew(ctx context.Context) (bool, error)   { return l.mutate(ctx, l.routes.ttl) }
func (l *RunnerLease) Release(ctx context.Context) (bool, error) { return l.mutate(ctx, 0) }

// Maintain runs in the registration handler, so no renewal can outlive it.
func (l *RunnerLease) Maintain(ctx context.Context, closed <-chan struct{}) {
	tick := time.NewTicker(l.routes.ttl / 3)
	defer tick.Stop()
	for {
		select {
		case <-closed:
			return
		case <-ctx.Done():
			return
		case <-tick.C:
			if ok, err := l.Renew(ctx); err != nil || !ok {
				return
			}
		}
	}
}
