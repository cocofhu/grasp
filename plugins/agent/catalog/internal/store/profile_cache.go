package store

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"time"
	"unicode/utf8"

	"github.com/redis/go-redis/v9"

	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/profile"
	"github.com/cocofhu/grasp/plugins/agent/credentials/api/crypto"
)

const (
	profileTTL      = 5 * time.Minute
	profileTimeout  = 100 * time.Millisecond
	maxProfileBytes = 1 << 20
)

type profileCache struct {
	client *redis.Client
	prefix string
}

// Bind the encrypted profile to the key and immutable snapshot. A stale fill
// racing a save (including a save by an older server) cannot restore grants.
type profileEntry struct {
	Key             string
	Payload         string
	Agent           agentapi.Agent
	ExecutableFiles map[string]bool
}

// EnableProfileCache enables optional, lazy reads before serving the catalog.
func (v *Versions) EnableProfileCache(tenant, url string) {
	if url == "" || tenant == "" {
		return
	}
	opts, err := redis.ParseURL(url)
	if err != nil {
		return
	}
	opts.MaxRetries = -1
	opts.ContextTimeoutEnabled = true
	opts.DialTimeout = profileTimeout
	v.profiles = &profileCache{client: redis.NewClient(opts), prefix: "grasp:" + tenant + ":agent:v2:"}
}

// ReadProfile checks Redis first. SQL remains the authority for the current
// snapshot. A hit skips both restoring the checkout and walking its files.
func (v *Versions) ReadProfile(name string, read func(string) (agentapi.Agent, bool, error)) (agentapi.Agent, bool, error) {
	v.lifetime.RLock()
	defer v.lifetime.RUnlock()
	if v.closed {
		return agentapi.Agent{}, false, os.ErrClosed
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	entry, fill := v.profiles.get(ctx, name)
	h, err := v.current(ctx)
	if err != nil {
		return agentapi.Agent{}, false, err
	}
	if entry != nil && entry.Payload == h.Payload {
		return entry.Agent, true, nil
	}
	root, err := v.viewAt(ctx, h)
	if err != nil {
		return agentapi.Agent{}, false, err
	}
	a, ok, err := read(root)
	if fill && err == nil && ok {
		v.profiles.put(ctx, h.Payload, a)
	}
	return a, ok, err
}

// A Redis outage skips the fill as well, so a miss pays at most one timeout.
func (c *profileCache) get(ctx context.Context, name string) (*profileEntry, bool) {
	if c == nil || name == "" || profile.SanitizeAgentPath(name) != name {
		return nil, false
	}
	key := c.prefix + name
	ctx, cancel := context.WithTimeout(ctx, profileTimeout)
	defer cancel()
	encrypted, err := c.client.Get(ctx, key).Result()
	if err != nil {
		return nil, errors.Is(err, redis.Nil)
	}
	plain, err := crypto.Decrypt(encrypted)
	var e profileEntry
	if err != nil || json.Unmarshal([]byte(plain), &e) != nil || e.Key != key || e.Agent.Name != name {
		return nil, true
	}
	e.Agent.ExecutableFiles = e.ExecutableFiles
	return &e, true
}

func (c *profileCache) put(ctx context.Context, payload string, a agentapi.Agent) {
	// Skip large or binary workspaces. JSON would replace invalid UTF-8.
	size := 0
	for _, file := range a.Files {
		size += len(file.Content)
		if size > maxProfileBytes || !utf8.ValidString(file.Content) || !utf8.ValidString(file.Path) {
			return
		}
	}
	key := c.prefix + a.Name
	raw, err := json.Marshal(profileEntry{Key: key, Payload: payload, Agent: a, ExecutableFiles: a.ExecutableFiles})
	if err != nil || len(raw) > maxProfileBytes {
		return
	}
	encrypted, err := crypto.Encrypt(string(raw))
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, profileTimeout)
	defer cancel()
	_ = c.client.Set(ctx, key, encrypted, profileTTL).Err()
}
