package plugintest

import (
	"context"
	"testing"

	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
)

// QueueRedis is the subset used by the session integration fixtures.
type QueueRedis interface {
	turnqueue.Wakeups
	turnqueue.DeltaStore
	Close(context.Context) error
}

type queueRedisConfig struct {
	ctx         context.Context
	url, tenant string
}

func (c queueRedisConfig) TenantID() string { return c.tenant }

// OpenQueueRedis opens one connection per controller. The generated test
// assembly binds the real provider only when the product includes Redis.
func OpenQueueRedis(t testing.TB, url, tenant string) QueueRedis {
	t.Helper()
	if url == "" || !Selected("redis") {
		return nil
	}
	c := queueRedisConfig{ctx: t.Context(), url: url, tenant: tenant}
	client, err := c.open()
	if err != nil {
		t.Fatal(err)
	}
	if !client.Enabled() {
		t.Fatal("missing Redis delta provider")
	}
	t.Cleanup(func() {
		if err := client.Close(context.Background()); err != nil {
			t.Error(err)
		}
	})
	return client
}
