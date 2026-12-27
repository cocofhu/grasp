package plugintest

import (
	"context"
	"os"
	"testing"

	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
)

type wakeupNode struct {
	ctx         context.Context
	url, tenant string
}

func (n wakeupNode) TenantID() string { return n.tenant }

type wakeupService interface {
	turnqueue.Wakeups
	Close(context.Context) error
}

// QueueWakeups opens an independent publisher and subscriber for a test
// replica. A build without the optional service uses the SQL path.
func QueueWakeups(t testing.TB, tenant string) turnqueue.Wakeups {
	t.Helper()
	addr := os.Getenv("TEST_REDIS_ADDR")
	if addr == "" || !Selected("redis") {
		return nil
	}
	client, err := openWakeups(wakeupNode{ctx: t.Context(), url: "redis://" + addr, tenant: tenant})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := client.Close(context.Background()); err != nil {
			t.Error(err)
		}
	})
	return client
}
