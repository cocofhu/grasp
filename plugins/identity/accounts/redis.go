package identity

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

// OpenRedis connects the server and the setup command to the same account keys.
func OpenRedis(ctx context.Context, url string) (*redis.Client, error) {
	if url == "" {
		return nil, errors.New("GRASP_REDIS_URL is required for account setup")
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
		return nil, errors.Join(fmt.Errorf("cannot connect to Redis for accounts: %w", err), client.Close())
	}
	return client, nil
}
