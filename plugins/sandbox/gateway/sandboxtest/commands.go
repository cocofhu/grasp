package sandboxtest

import (
	"context"
	"errors"
	"io"
	"sync"

	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
)

// Commands gives a fixture its own guest emulator, including temporary
// replacements for failures while work is running on another goroutine.
type Commands struct {
	mu      sync.Mutex
	execute gateway.CommandExecutor
}

func (c *Commands) Set(fn gateway.CommandExecutor) func() {
	c.mu.Lock()
	old := c.execute
	c.execute = fn
	c.mu.Unlock()
	return func() { c.Set(old) }
}

func (c *Commands) Run(ctx context.Context, host string, port int, command string, stdin io.Reader) ([]byte, error) {
	c.mu.Lock()
	execute := c.execute
	c.mu.Unlock()
	if execute == nil {
		return nil, errors.New("fake gateway has no guest")
	}
	return execute(ctx, host, port, command, stdin)
}
